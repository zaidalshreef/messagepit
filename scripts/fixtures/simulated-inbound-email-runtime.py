#!/usr/bin/env python3
"""Exercise incoming-email recovery in a network-isolated test container."""
import base64
import http.cookiejar
import http.server
import json
import os
from pathlib import Path
import sqlite3
import subprocess
import threading
import time
import urllib.error
import urllib.parse
import urllib.request

MODE = os.environ.get("DEVLAB_INBOUND_EMAIL_RESTART_FIXTURE")
if MODE not in ("open", "local") or os.environ.get("MP_DATABASE") != "/tmp/devlab.db":
    raise SystemExit("Refusing to run outside the disposable incoming email fixture")
with open("/proc/mounts", encoding="utf-8") as mounts:
    if not any(line.split()[1:3] == ["/tmp", "tmpfs"] for line in mounts):
        raise SystemExit("The incoming email fixture needs a disposable tmpfs")

ORIGIN = "http://127.0.0.1:8025"
CAPTURE = "http://127.0.0.1:8100"
CALLBACK = "http://127.0.0.1:19080/incoming"
events = []
lock = threading.Lock()
first_received = threading.Event()
release_first = threading.Event()


class Receiver(http.server.BaseHTTPRequestHandler):
    def log_message(self, *_args):
        pass

    def do_POST(self):
        if self.path != "/incoming":
            self.send_error(404)
            return
        body = self.rfile.read(int(self.headers.get("Content-Length", "0")))
        with lock:
            events.append({"body": body, "simulated": self.headers.get("X-MIM-DevLab-Simulation") == "true"})
            first = len(events) == 1
        if first:
            first_received.set()
            release_first.wait(60)
        try:
            self.send_response(200)
            self.end_headers()
        except (BrokenPipeError, ConnectionResetError):
            pass


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()), NoRedirect())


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


def login():
    form = urllib.parse.urlencode({"username": "admin", "password": os.environ["MP_LOCAL_ADMIN_PASSWORD"]}).encode()
    request("POST", "/auth/login", form, expected=303, headers={"Content-Type": "application/x-www-form-urlencoded"})


def start_application(log):
    process = subprocess.Popen([
        "/tmp/devlab", "--listen", "127.0.0.1:8025", "--smtp", "127.0.0.1:1025", "--sendgrid", "127.0.0.1:8100",
        "--twilio", "", "--oursms", "", "--webhook", "", "--scoped-inbound-email-policy-file", "/tmp/incoming-email-policy.json",
    ], stdout=log, stderr=subprocess.STDOUT)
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


Path("/tmp/incoming-email-policy.json").write_text('{"targets":[]}', encoding="utf-8")
receiver = http.server.ThreadingHTTPServer(("127.0.0.1", 19080), Receiver)
threading.Thread(target=receiver.serve_forever, daemon=True).start()
application = None
try:
    with open("/tmp/application.log", "wb") as log:
        application = start_application(log)
        credential = ""
        if MODE == "local":
            login()
            group = request("POST", "/api/v1/groups", {"name": "Synthetic incoming email restart"}, expected=201)["id"]
            project = request("POST", f"/api/v1/groups/{group}/projects", {"name": "Restart project"}, expected=201)["id"]
            environment = request("GET", f"/api/v1/projects/{project}/environments")["environments"][0]["id"]
            token = request("POST", f"/api/v1/environments/{environment}/tokens", {"name": "Sender", "role": "developer", "ttl_seconds": 3600}, expected=201)
            credential = token["secret"]
        else:
            environment = "__messagepit_legacy_environment__"
        Path("/tmp/incoming-email-policy.next").write_text(json.dumps({"targets": [{"environment_id": environment, "url": CALLBACK, "allowed_ips": ["127.0.0.1/32"]}]}), encoding="utf-8")
        os.replace("/tmp/incoming-email-policy.next", "/tmp/incoming-email-policy.json")
        mime = ("From: sender@example.test\r\nTo: receiver+42@example.test\r\nSubject: Synthetic incoming restart\r\n"
                "MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=message\r\n\r\n"
                "--message\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nSynthetic private body\r\n"
                "--message\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=sample.bin\r\nContent-Transfer-Encoding: base64\r\n\r\nAAH+/w==\r\n"
                "--message\r\nContent-Type: text/plain; charset=iso-8859-1\r\nContent-Disposition: attachment; filename=cafe.txt\r\nContent-Transfer-Encoding: base64\r\n\r\nY2Fm6Q==\r\n--message--\r\n").encode()
        form = (b'--fixture\r\nContent-Disposition: form-data; name="to"\r\n\r\nreceiver+42@example.test\r\n'
                b'--fixture\r\nContent-Disposition: form-data; name="message"; filename="message.eml"\r\n'
                b'Content-Type: message/rfc822\r\n\r\n' + mime + b'\r\n--fixture--\r\n')
        headers = {"Content-Type": "multipart/form-data; boundary=fixture"}
        if credential:
            headers["Authorization"] = "Basic " + base64.b64encode(("api:" + credential).encode()).decode()
        request("POST", "/v3/example.test/messages.mime", form, expected=200, headers=headers, origin=CAPTURE)
        records = request("GET", f"/api/v1/environments/{environment}/messages")["messages"]
        if len(records) != 1:
            raise AssertionError("Synthetic capture was missing")
        record = records[0]["ID"]
        result = request("POST", f"/api/v1/environments/{environment}/messages/{record}/incoming", {
            "recipient": "receiver+42@example.test", "callback_url": CALLBACK,
        }, expected=202)
        if not first_received.wait(5):
            raise AssertionError("The incoming event did not reach the receiver")
        application.kill()
        application.wait(timeout=10)
        application = None
        release_first.set()
        with sqlite3.connect("file:/tmp/devlab.db?mode=ro", uri=True) as database:
            row = database.execute("SELECT Events, Step FROM email_callback_jobs WHERE ID = ?", (result["id"],)).fetchone()
            if not row or row[1] != 0 or "Synthetic private body" in row[0] or "AAH+/w==" in row[0] or "Y2Fm6Q==" in row[0] or (credential and credential in row[0]):
                raise AssertionError("The pending event was missing or retained message contents")
        if credential:
            for path in Path("/tmp").glob("devlab.db*"):
                if path.is_file() and credential.encode() in path.read_bytes():
                    raise AssertionError("A service credential was written to the database")
        start = time.monotonic()
        application = start_application(log)
        deadline = time.monotonic() + 45
        while time.monotonic() < deadline:
            with lock:
                seen = list(events)
            if len(seen) >= 2:
                break
            time.sleep(.1)
        if len(seen) != 2 or not all(item["simulated"] for item in seen) or seen[0]["body"] != seen[1]["body"]:
            raise AssertionError("Restart did not replay the same incoming event")
        incoming = json.loads(seen[1]["body"])
        files = {part["Name"]: part["Content"] for part in incoming["Attachments"]}
        types = {part["Name"]: part["ContentType"] for part in incoming["Attachments"]}
        if incoming["MessageID"] != result["id"] or incoming["OriginalRecipient"] != "receiver+42@example.test" or incoming["MailboxHash"] != "42" or incoming["TextBody"].strip() != "Synthetic private body" or files != {"sample.bin": "AAH+/w==", "cafe.txt": "Y2Fm6Q=="} or "charset=iso-8859-1" not in types.get("cafe.txt", ""):
            raise AssertionError("The recovered event did not preserve its content")
        if MODE == "local":
            login()
        deadline = time.monotonic() + 5
        while True:
            report = request("GET", f"/api/v1/environments/{environment}/messages/{record}/callback")
            if report.get("completed") == 1:
                break
            if time.monotonic() > deadline:
                raise AssertionError("Recovered incoming callback report did not complete")
            time.sleep(.1)
        if report.get("total") != 1 or any(value in json.dumps(report) for value in (CALLBACK, "Synthetic private body", "receiver+42@example.test", "AAH+/w==", "Y2Fm6Q==")):
            raise AssertionError("Callback activity is incomplete or exposes private data")
        with sqlite3.connect("file:/tmp/devlab.db?mode=ro", uri=True) as database:
            if database.execute("SELECT COUNT(*) FROM email_callback_jobs").fetchone()[0] != 0:
                raise AssertionError("Completed incoming event remained in the queue")
        print(json.dumps({"result": "PASS", "mode": MODE, "checks": ["SIGKILL recovery", "stable incoming event", "attachment fidelity", "at-least-once replay", "activity privacy", "queue cleanup"], "recovery_seconds": round(time.monotonic() - start, 1)}))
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
