#!/usr/bin/env python3
"""Exercise scoped email callback recovery in an isolated synthetic runtime."""
import base64
import http.cookiejar
import http.server
import json
import os
from pathlib import Path
import smtplib
import sqlite3
import subprocess
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request

MODE = os.environ.get("DEVLAB_EMAIL_CALLBACK_FIXTURE")
if MODE not in ("open", "local") or os.environ.get("MP_DATABASE") != "/tmp/devlab.db":
    raise SystemExit("Refusing to run outside the disposable email callback fixture")
with open("/proc/mounts", encoding="utf-8") as mounts:
    if not any(line.split()[1:3] == ["/tmp", "tmpfs"] for line in mounts):
        raise SystemExit("The email callback fixture needs a disposable tmpfs")

ORIGIN = "http://127.0.0.1:8025"
CALLBACK = "http://127.0.0.1:19082/events"
state = {"events": []}
lock = threading.Lock()
first_received = threading.Event()
release_first = threading.Event()


class Receiver(http.server.BaseHTTPRequestHandler):
    def log_message(self, *_args):
        pass

    def do_POST(self):
        if self.path != "/events":
            self.send_error(404)
            return
        body = self.rfile.read(int(self.headers.get("Content-Length", "0")))
        try:
            payload = json.loads(body)
            signature = base64.b64decode(self.headers.get("X-Twilio-Email-Event-Webhook-Signature", ""), validate=True)
            timestamp = self.headers.get("X-Twilio-Email-Event-Webhook-Timestamp", "").encode()
            with tempfile.NamedTemporaryFile(dir="/tmp") as signed:
                signed.write(signature)
                signed.flush()
                verified = subprocess.run(["openssl", "dgst", "-sha256", "-verify", "/tmp/public.pem", "-signature", signed.name],
                                          input=timestamp + body, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=False).returncode == 0
            valid = len(payload) == 1 and self.headers.get("X-MIM-DevLab-Simulation") == "true" and verified
            event = {"name": payload[0].get("event", ""), "id": payload[0].get("sg_event_id", ""),
                     "recipient": payload[0].get("email", ""), "valid": valid,
                     "private_body": b"Synthetic private body" in body or b"SMTP private body" in body}
        except (ValueError, TypeError, KeyError):
            event = {"name": "invalid", "id": "", "recipient": "", "valid": False, "private_body": False}
        with lock:
            state["events"].append(event)
            first = len(state["events"]) == 1
        if first:
            first_received.set()
            release_first.wait(60)
        try:
            self.send_response(204)
            self.end_headers()
        except (BrokenPipeError, ConnectionResetError):
            pass


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


opener = urllib.request.build_opener(urllib.request.ProxyHandler({}),
                                     urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()), NoRedirect())


def request(method, path, body=None, expected=200, headers=None, origin=ORIGIN):
    headers = {**(headers or {}), "Origin": ORIGIN}
    if isinstance(body, dict):
        body = json.dumps(body).encode()
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(origin + path, data=body, headers=headers, method=method)
    try:
        response = opener.open(req, timeout=10)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        data = response.read()
        if response.status != expected:
            raise AssertionError(f"Synthetic request returned {response.status}, expected {expected}")
        return json.loads(data) if data and response.headers.get_content_type() == "application/json" else data


def start_application(log, environment):
    args = [
        "/tmp/devlab", "--listen", "127.0.0.1:8025", "--smtp", "127.0.0.1:1025",
        "--sendgrid", "127.0.0.1:8100", "--twilio", "", "--oursms", "", "--webhook", "",
        "--scoped-email-callback-policy-file", "/tmp/email-policy.json", "--email-webhook-event-delay", "1s",
    ]
    if MODE == "local":
        args.append("--smtp-auth-allow-insecure")
    process = subprocess.Popen(args, env=environment, stdout=log, stderr=subprocess.STDOUT)
    deadline = time.monotonic() + 20
    while time.monotonic() < deadline:
        if process.poll() is not None:
            raise AssertionError("Synthetic application stopped before readiness")
        try:
            request("GET", "/readyz")
            return process
        except (OSError, AssertionError):
            time.sleep(.1)
    raise AssertionError("Synthetic application did not become ready")


subprocess.run(["openssl", "ecparam", "-name", "prime256v1", "-genkey", "-noout", "-out", "/tmp/key.pem"],
               stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=True)
subprocess.run(["openssl", "pkey", "-in", "/tmp/key.pem", "-pubout", "-out", "/tmp/public.pem"],
               stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=True)
key_der = subprocess.check_output(["openssl", "ec", "-in", "/tmp/key.pem", "-outform", "DER"], stderr=subprocess.DEVNULL)
signing_key = base64.b64encode(key_der).decode()
environment = dict(os.environ, MP_EMAIL_WEBHOOK_SIGNING_KEY=signing_key)
Path("/tmp/email-policy.json").write_text('{"targets":[]}', encoding="utf-8")
receiver = http.server.ThreadingHTTPServer(("127.0.0.1", 19082), Receiver)
threading.Thread(target=receiver.serve_forever, daemon=True).start()
application = None
try:
    with open("/tmp/application.log", "wb") as log:
        application = start_application(log, environment)
        credential = ""
        credential_id = ""
        if MODE == "local":
            login = urllib.parse.urlencode({"username": "admin", "password": os.environ["MP_LOCAL_ADMIN_PASSWORD"]}).encode()
            request("POST", "/auth/login", login, expected=303, headers={"Content-Type": "application/x-www-form-urlencoded"})
            group = request("POST", "/api/v1/groups", {"name": "Synthetic email callback"}, expected=201)["id"]
            project = request("POST", f"/api/v1/groups/{group}/projects", {"name": "Restart project"}, expected=201)["id"]
            scope = request("GET", f"/api/v1/projects/{project}/environments")["environments"][0]["id"]
            token = request("POST", f"/api/v1/environments/{scope}/tokens", {"name": "Sender", "role": "developer", "ttl_seconds": 3600}, expected=201)
            credential, credential_id = token["secret"], token["token"]["id"]
        else:
            scope = "__messagepit_legacy_environment__"
        Path("/tmp/email-policy.next").write_text(json.dumps({"targets": [{"environment_id": scope, "url": CALLBACK, "allowed_ips": ["127.0.0.1/32"]}]}), encoding="utf-8")
        os.replace("/tmp/email-policy.next", "/tmp/email-policy.json")
        payload = {"from": {"email": "sender@example.test"}, "personalizations": [{"to": [{"email": "receiver@example.test"}]}],
                   "subject": "Synthetic callback restart", "content": [{"type": "text/plain", "value": "Synthetic private body"}]}
        headers = {"Authorization": "Bearer " + credential} if credential else {}
        request("POST", "/v3/mail/send", payload, expected=202, headers=headers, origin="http://127.0.0.1:8100")
        if not first_received.wait(5):
            raise AssertionError("The first email callback did not reach the receiver")
        application.kill()
        application.wait(timeout=10)
        application = None
        release_first.set()
        with sqlite3.connect("file:/tmp/devlab.db?mode=ro", uri=True) as database:
            row = database.execute("SELECT RecordID, Events, Step FROM email_callback_jobs").fetchone()
            if not row or row[2] != 0 or "Synthetic private body" in row[1] or signing_key in row[1] or (credential and credential in row[1]):
                raise AssertionError("The interrupted callback was missing or retained private input")
            record_id = row[0]
        for path in Path("/tmp").glob("devlab.db*"):
            if path.is_file() and (signing_key.encode() in path.read_bytes() or (credential and credential.encode() in path.read_bytes())):
                raise AssertionError("A callback credential was written to the database")
        start = time.monotonic()
        application = start_application(log, environment)
        deadline = time.monotonic() + 45
        while time.monotonic() < deadline:
            with lock:
                events = list(state["events"])
            if len(events) >= 3:
                break
            time.sleep(.1)
        if [event["name"] for event in events] != ["processed", "processed", "delivered"] or not all(event["valid"] and not event["private_body"] for event in events):
            raise AssertionError("Restart did not preserve valid signed email events")
        if not events[0]["id"] or events[0]["id"] != events[1]["id"] or events[1]["id"] == events[2]["id"]:
            raise AssertionError("Restart changed the event identity")
        deadline = time.monotonic() + 5
        while True:
            if MODE == "local":
                login = urllib.parse.urlencode({"username": "admin", "password": os.environ["MP_LOCAL_ADMIN_PASSWORD"]}).encode()
                request("POST", "/auth/login", login, expected=303, headers={"Content-Type": "application/x-www-form-urlencoded"})
            report = request("GET", f"/api/v1/environments/{scope}/messages/{record_id}/callback")
            if report.get("completed") == 1:
                break
            if time.monotonic() > deadline:
                raise AssertionError("Recovered email callback activity did not complete")
            time.sleep(.1)
        if report.get("total") != 1 or any(value in json.dumps(report) for value in (CALLBACK, "receiver@example.test", signing_key)):
            raise AssertionError("Email callback activity is incomplete or exposes private data")
        with sqlite3.connect("file:/tmp/devlab.db?mode=ro", uri=True) as database:
            if database.execute("SELECT COUNT(*) FROM email_callback_jobs").fetchone()[0] != 0:
                raise AssertionError("Completed callback remained in the queue")
        recovery_seconds = round(time.monotonic() - start, 1)
        with smtplib.SMTP("127.0.0.1", 1025, timeout=10) as smtp:
            smtp.ehlo()
            if MODE == "local":
                smtp.login("mpt_" + credential_id, credential)
            smtp.sendmail("sender@example.test", ["smtp-one@example.test", "smtp-blind@example.test"],
                          "From: sender@example.test\r\nTo: smtp-one@example.test, header-only@example.test\r\nSubject: Synthetic SMTP\r\n\r\nSMTP private body\r\n")
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline:
            with lock:
                smtp_events = list(state["events"])[3:]
            if len(smtp_events) >= 4:
                break
            time.sleep(.1)
        if len(smtp_events) != 4 or not all(event["valid"] and not event["private_body"] for event in smtp_events):
            raise AssertionError("SMTP callbacks were missing or invalid")
        for recipient in ("smtp-one@example.test", "smtp-blind@example.test"):
            if [event["name"] for event in smtp_events if event["recipient"] == recipient] != ["processed", "delivered"]:
                raise AssertionError("SMTP callback recipients or order were incorrect")
        deadline = time.monotonic() + 5
        while True:
            with sqlite3.connect("file:/tmp/devlab.db?mode=ro", uri=True) as database:
                pending = database.execute("SELECT COUNT(*) FROM email_callback_jobs").fetchone()[0]
            if pending == 0:
                break
            if time.monotonic() > deadline:
                raise AssertionError("SMTP callback work was not cleaned up")
            time.sleep(.1)
        print(json.dumps({"result": "PASS", "mode": MODE, "checks": ["SIGKILL recovery", "ECDSA signatures", "stable event IDs", "at-least-once replay", "activity privacy", "SMTP envelope", "queue cleanup"], "recovery_seconds": recovery_seconds}))
finally:
    release_first.set()
    if application is not None and application.poll() is None:
        application.terminate()
        try:
            application.wait(timeout=10)
        except subprocess.TimeoutExpired:
            application.kill()
            application.wait(timeout=10)
    receiver.shutdown()
    receiver.server_close()
