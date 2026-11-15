#!/usr/bin/env python3
"""Compare a pinned local Mailpit release with a disposable DevLab instance."""

import argparse
import contextlib
import email
import email.policy
import hashlib
import http.client
import json
import os
import pathlib
import poplib
import re
import signal
import smtplib
import socket
import subprocess
import tempfile
import time
import urllib.parse


REFERENCE_SHA256 = "07689c5ee40a18141185282adb616b60ad8aa3c4f04158a14b178c7b5e2efb0e"
REFERENCE_VERSION = "Mailpit v1.33.1 (3bc38efc5c4687659b9099eb2c8d8f6e76113f11)"
POP_USER = "synthetic-matrix"
POP_PASSWORD = "synthetic-matrix-password"
ATTACHMENT = b"synthetic attachment"
SUBJECTS = ["مفدار – compat", "Matrix second", "Matrix third"]


BASELINE = b'''From: =?ISO-8859-1?Q?Andr=E9?= <sender@example.test>\r
To: Developer <developer@example.test>\r
Bcc: old@example.test\r
Subject: =?UTF-8?B?2YXZgdiv2KfYsSDigJMgY29tcGF0?=\r
Message-ID: <synthetic-mailpit-compat@example.test>\r
MIME-Version: 1.0\r
Content-Type: multipart/mixed; boundary="compat-boundary"\r
\r
--compat-boundary\r
Content-Type: text/plain; charset=utf-8\r
Content-Transfer-Encoding: base64\r
\r
U3ludGhldGljIGNvbXBhdGliaWxpdHkgZml4dHVyZS4=\r
--compat-boundary\r
Content-Type: text/plain\r
Content-Disposition: attachment; filename*=iso-8859-1''caf%E9.txt\r
Content-Transfer-Encoding: base64\r
\r
c3ludGhldGljIGF0dGFjaG1lbnQ=\r
--compat-boundary--\r
'''


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def verify_connected_peer(process, connection):
    local_ip, local_port = connection.getsockname()
    remote_ip, remote_port = connection.getpeername()
    if local_ip != "127.0.0.1" or remote_ip != "127.0.0.1":
        raise RuntimeError("fixture connection is not loopback")
    server_end = f"n{remote_ip}:{remote_port}->{local_ip}:{local_port}"
    deadline = time.monotonic() + 2
    while time.monotonic() < deadline:
        if process.poll() is not None:
            raise RuntimeError("fixture process exited before connection verification")
        try:
            result = subprocess.run(
                ["lsof", "-nP", "-a", "-p", str(process.pid), "-iTCP", "-sTCP:ESTABLISHED", "-Fn"],
                capture_output=True, text=True, timeout=3, check=False,
            )
        except (OSError, subprocess.SubprocessError) as error:
            raise RuntimeError("cannot inspect fixture connection") from error
        if result.returncode not in (0, 1):
            raise RuntimeError("cannot inspect fixture connection")
        if server_end in result.stdout.splitlines():
            if process.poll() is not None:
                raise RuntimeError("fixture process exited during connection verification")
            return
        time.sleep(0.05)
    raise RuntimeError("fixture process does not own the connected peer")


def verified_connection(process, port, timeout=5):
    connection = socket.create_connection(("127.0.0.1", port), timeout=timeout)
    try:
        verify_connected_peer(process, connection)
    except BaseException:
        connection.close()
        raise
    return connection


class FixtureSMTP(smtplib.SMTP):
    def __init__(self, process, port):
        self.fixture_process = process
        try:
            super().__init__("127.0.0.1", port, timeout=5)
        except BaseException:
            self.close()
            raise

    def _get_socket(self, _host, port, timeout):
        return verified_connection(self.fixture_process, port, timeout)


class FixturePOP3(poplib.POP3):
    def __init__(self, process, port):
        self.fixture_process = process
        self.sock = self.file = None
        try:
            super().__init__("127.0.0.1", port, timeout=5)
        except BaseException:
            self.close()
            raise

    def _create_socket(self, timeout):
        return verified_connection(self.fixture_process, self.port, timeout)


def response(process, port, path, method="GET", body=None):
    # Keep the verified connection open: a replacement listener cannot receive
    # bytes sent on an established socket, and http.client must not reconnect.
    with verified_connection(process, port) as sock:
        client = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
        client.auto_open = 0
        client.sock = sock
        try:
            headers = {"Content-Type": "application/json"} if body is not None else {}
            client.request(method, path, body=body, headers=headers)
            result = client.getresponse()
            return result.status, result.read()
        finally:
            client.close()


def json_response(process, port, path, method="GET", body=None):
    code, content = response(process, port, path, method, body)
    if code != 200:
        raise RuntimeError(f"{method} {path} returned {code}")
    return json.loads(content)


def reserve_ports(count):
    reservations = []
    try:
        for _ in range(count):
            sock = socket.socket()
            sock.bind(("127.0.0.1", 0))
            reservations.append(sock)
        return [sock.getsockname()[1] for sock in reservations]
    finally:
        for sock in reservations:
            sock.close()


def wait_for_owned_listeners(process, ports):
    # Never send to a pre-existing local service if a reserved port was taken.
    deadline = time.monotonic() + 15
    expected = {f"127.0.0.1:{port}" for port in ports}
    while time.monotonic() < deadline:
        if process.poll() is not None:
            raise RuntimeError(f"fixture process exited with {process.returncode}")
        result = subprocess.run(
            ["lsof", "-nP", "-a", "-p", str(process.pid), "-iTCP", "-sTCP:LISTEN", "-Fn"],
            capture_output=True, text=True, timeout=3, check=False,
        )
        names = {line[1:] for line in result.stdout.splitlines() if line.startswith("n")}
        if expected.issubset(names):
            return
        time.sleep(0.1)
    raise RuntimeError("fixture did not own all three loopback listeners")


@contextlib.contextmanager
def instance(binary, kind, directory):
    ports = reserve_ports(3)
    http_port, smtp_port, pop_port = ports
    args = [str(binary), "--listen", f"127.0.0.1:{http_port}",
            "--smtp", f"127.0.0.1:{smtp_port}", "--pop3", f"127.0.0.1:{pop_port}",
            "--database", str(directory / f"{kind}.db"), "--disable-version-check",
            "--smtp-disable-rdns"]
    if kind == "devlab":
        args.extend(["--sendgrid=", "--twilio=", "--oursms=", "--webhook="])
    env = {"PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "MP_POP3_AUTH": f"{POP_USER}:{POP_PASSWORD}"}
    with (directory / f"{kind}.log").open("wb") as log:
        process = subprocess.Popen(args, env=env, cwd=directory, stdout=log, stderr=subprocess.STDOUT)
        try:
            wait_for_owned_listeners(process, ports)
            yield http_port, smtp_port, pop_port, process
        finally:
            if process.poll() is None:
                process.terminate()
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=5)


def simple_message(number):
    return (f"From: sender@example.test\r\nTo: developer@example.test\r\n"
            f"Subject: Matrix {number}\r\nMessage-ID: <matrix-{number}@example.test>\r\n"
            f"\r\nSynthetic matrix message {number}.\r\n").encode()


def inspect(port, smtp_port, pop_port, process, observations):
    initial = json_response(process, port, "/api/v1/messages")
    if initial["total"] != 0:
        raise RuntimeError("refusing to use a nonempty mailbox")
    with contextlib.closing(FixtureSMTP(process, smtp_port)) as smtp:
        ehlo, _ = smtp.ehlo("compat.example.test")
        rejected = smtp.sendmail(
            "sender@example.test", ["developer@example.test", "old@example.test", "hidden@example.test"], BASELINE,
        )
        rejected = {address: [code, message.decode("utf-8", errors="replace")]
                    for address, (code, message) in rejected.items()}
        time.sleep(0.02)
        for number in ("second", "third"):
            smtp.sendmail("sender@example.test", ["developer@example.test"], simple_message(number))
            time.sleep(0.02)
        smtp.quit()

    pages = [json_response(process, port, f"/api/v1/messages?start={offset}&limit=2") for offset in (0, 2)]
    entries = pages[0]["messages"] + pages[1]["messages"]
    by_subject = {entry["Subject"]: entry["ID"] for entry in entries}
    if set(by_subject) != set(SUBJECTS):
        raise RuntimeError(f"unexpected fixture subjects: {sorted(by_subject)}")
    observations.update({
        "smtp_capture": {"ehlo": ehlo, "rejected": rejected},
        "list_pages": {"subjects": [entry["Subject"] for entry in entries],
                       "counts": [page["count"] for page in pages],
                       "totals": [page["total"] for page in pages]},
    })
    for key, query in (("search_subject", 'subject:"Matrix second"'), ("search_unicode", "مفدار")):
        result = json_response(process, port, "/api/v1/search?" + urllib.parse.urlencode({"query": query, "limit": 5}))
        observations[key] = {"count": result["messages_count"],
                             "subjects": [item["Subject"] for item in result["messages"]]}

    identifier = urllib.parse.quote(by_subject[SUBJECTS[0]], safe="")
    detail = json_response(process, port, f"/api/v1/message/{identifier}")
    headers = json_response(process, port, f"/api/v1/message/{identifier}/headers")
    attachments = detail["Attachments"]
    if len(attachments) != 1:
        raise RuntimeError("fixture attachment is missing or duplicated")
    part = attachments[0]
    part_id = urllib.parse.quote(part["PartID"], safe="")
    part_status, part_body = response(process, port, f"/api/v1/message/{identifier}/part/{part_id}")
    raw_status, raw = response(process, port, f"/api/v1/message/{identifier}/raw?dl=1")
    parsed = email.message_from_bytes(raw, policy=email.policy.default)
    raw_attachments = [item.get_payload(decode=True) for item in parsed.iter_attachments()]
    observations["detail"] = {"subject": detail["Subject"], "from": detail["From"],
                              "bcc": sorted(item["Address"] for item in detail["Bcc"]),
                              "text": detail["Text"], "attachment_name": part["FileName"],
                              "attachment_type": part["ContentType"], "attachment_size": part["Size"]}
    observations["headers_and_downloads"] = {
        "bcc": headers.get("Bcc"), "part_status": part_status, "part_bytes": part_body.hex(),
        "raw_status": raw_status, "raw_subject": str(parsed["Subject"]),
        "raw_attachment_bytes": [item.hex() for item in raw_attachments],
    }

    with contextlib.closing(FixturePOP3(process, pop_port)) as wrong_client:
        wrong_client.user(POP_USER)
        try:
            wrong_client.pass_("synthetic-wrong-password")
            bad_password_accepted = True
        except poplib.error_proto:
            bad_password_accepted = False
    with contextlib.closing(FixturePOP3(process, pop_port)) as client:
        client.user(POP_USER)
        client.pass_(POP_PASSWORD)
        count, _ = client.stat()
        _, listing, _ = client.list()
        _, identifiers, _ = client.uidl()
        subjects = []
        for number in range(1, count + 1):
            _, lines, _ = client.retr(number)
            message = email.message_from_bytes(b"\r\n".join(lines) + b"\r\n", policy=email.policy.default)
            subjects.append(str(message["Subject"]))
        client.quit()
    observations["pop3"] = {"bad_password_accepted": bad_password_accepted,
                            "count": count, "list_count": len(listing), "uidl_count": len(identifiers),
                            "unique_uidls": len({item.split(maxsplit=1)[-1] for item in identifiers}),
                            "subjects": sorted(subjects)}

    body = json.dumps({"IDs": [by_subject[SUBJECTS[0]]], "Read": False}).encode()
    unread_status, _ = response(process, port, "/api/v1/messages", "PUT", body)
    unread = json_response(process, port, "/api/v1/messages")["unread"]
    body = json.dumps({"IDs": [by_subject[SUBJECTS[0]]], "Read": True}).encode()
    read_status, _ = response(process, port, "/api/v1/messages", "PUT", body)
    read = json_response(process, port, "/api/v1/messages")["unread"]
    body = json.dumps({"IDs": [by_subject[SUBJECTS[1]]]}).encode()
    delete_status, _ = response(process, port, "/api/v1/messages", "DELETE", body)
    after_delete = json_response(process, port, "/api/v1/messages")
    observations["read_and_delete"] = {"unread_status": unread_status, "unread": unread,
                                       "read_status": read_status, "after_read": read,
                                       "delete_status": delete_status,
                                       "remaining": sorted(item["Subject"] for item in after_delete["messages"])}

    # v1.33.1 treats an unknown key as an empty ID list; DevLab rejects it.
    bad_status, _ = response(process, port, "/api/v1/messages", "DELETE", b'{"ID":["synthetic"]}')
    observations["unknown_delete_field"] = {"status": bad_status,
                                             "remaining": json_response(process, port, "/api/v1/messages")["total"]}


def expected_observations():
    return {
        "smtp_capture": {"ehlo": 250, "rejected": {}},
        "list_pages": {"subjects": list(reversed(SUBJECTS)), "counts": [2, 1], "totals": [3, 3]},
        "search_subject": {"count": 1, "subjects": [SUBJECTS[1]]},
        "search_unicode": {"count": 1, "subjects": [SUBJECTS[0]]},
        "detail": {"subject": SUBJECTS[0], "from": {"Name": "André", "Address": "sender@example.test"},
                   "bcc": ["hidden@example.test", "old@example.test"], "text": "Synthetic compatibility fixture.",
                   "attachment_name": "café.txt", "attachment_type": "text/plain", "attachment_size": 20},
        "headers_and_downloads": {"bcc": ["old@example.test, hidden@example.test"], "part_status": 200,
                                  "part_bytes": ATTACHMENT.hex(), "raw_status": 200, "raw_subject": SUBJECTS[0],
                                  "raw_attachment_bytes": [ATTACHMENT.hex()]},
        "pop3": {"bad_password_accepted": False, "count": 3, "list_count": 3,
                 "uidl_count": 3, "unique_uidls": 3, "subjects": sorted(SUBJECTS)},
        "read_and_delete": {"unread_status": 200, "unread": 3, "read_status": 200, "after_read": 2,
                            "delete_status": 200, "remaining": sorted([SUBJECTS[0], SUBJECTS[2]])},
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--mailpit", required=True, type=pathlib.Path)
    parser.add_argument("--devlab", required=True, type=pathlib.Path)
    parser.add_argument("--devlab-revision", required=True)
    args = parser.parse_args()
    reference, candidate = args.mailpit.resolve(strict=True), args.devlab.resolve(strict=True)
    if digest(reference) != REFERENCE_SHA256:
        raise SystemExit("Mailpit binary does not match the pinned v1.33.1 macOS ARM64 release")
    if not all(path.is_file() and os.access(path, os.X_OK) for path in (reference, candidate)):
        raise SystemExit("both supplied binaries must be executable files")
    if reference == candidate or not re.fullmatch(r"[0-9a-f]{40}", args.devlab_revision):
        raise SystemExit("supply a separate DevLab binary and its full source commit")

    with tempfile.TemporaryDirectory(prefix="devlab-mailpit-matrix-") as directory:
        observations = {"mailpit": {}, "devlab": {}}
        for kind, binary in (("mailpit", reference), ("devlab", candidate)):
            try:
                with instance(binary, kind, pathlib.Path(directory)) as ports:
                    inspect(*ports, observations[kind])
            except Exception as error:
                observations[kind]["fixture_error"] = f"{type(error).__name__}: {error}"
    names = observations["mailpit"].keys() | observations["devlab"].keys()
    differences = sorted(name for name in names if name != "unknown_delete_field"
                         and observations["mailpit"].get(name) != observations["devlab"].get(name))
    expected_failures = {kind: sorted(name for name, expected in expected_observations().items()
                                      if results.get(name) != expected)
                         for kind, results in observations.items()}
    expected_delete = (observations["mailpit"].get("unknown_delete_field") == {"status": 200, "remaining": 0}
                       and observations["devlab"].get("unknown_delete_field") == {"status": 400, "remaining": 2})
    result = {"reference": REFERENCE_VERSION, "reference_binary_sha256": digest(reference),
              "fixture_sha256": digest(pathlib.Path(__file__).resolve()),
              "devlab_revision": args.devlab_revision, "devlab_binary_sha256": digest(candidate),
              "observations": observations, "unexpected_differences": differences,
              "expected_value_failures": expected_failures, "expected_strict_delete_difference": expected_delete}
    print(json.dumps(result, ensure_ascii=False, indent=2))
    if (differences or any(expected_failures.values()) or not expected_delete
            or any("fixture_error" in results for results in observations.values())):
        raise SystemExit(1)


if __name__ == "__main__":
    def interrupt(_signum, _frame):
        raise KeyboardInterrupt

    signal.signal(signal.SIGTERM, interrupt)
    try:
        main()
    except KeyboardInterrupt:
        raise SystemExit("Interrupted; temporary fixture processes were stopped")
