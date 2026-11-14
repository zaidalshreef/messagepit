#!/usr/bin/env python3
"""Exercise incoming-message recovery in a network-isolated test container."""
import base64
import hashlib
import hmac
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

MODE = os.environ.get("DEVLAB_INBOUND_SMS_RESTART_FIXTURE")
if MODE not in ("open", "local") or os.environ.get("MP_DATABASE") != "/tmp/devlab.db":
    raise SystemExit("Refusing to run outside the disposable incoming SMS fixture")
with open("/proc/mounts", encoding="utf-8") as mounts:
    if not any(line.split()[1:3] == ["/tmp", "tmpfs"] for line in mounts):
        raise SystemExit("The incoming SMS fixture needs a disposable tmpfs")

ORIGIN = "http://127.0.0.1:8025"
CALLBACK = "http://127.0.0.1:19080/incoming"
KEY = os.environ["MP_TWILIO_AUTH_TOKEN"]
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
        params = urllib.parse.parse_qs(body.decode(), keep_blank_values=True)
        material = CALLBACK + "".join(key + params[key][0] for key in sorted(params))
        expected = base64.b64encode(hmac.new(KEY.encode(), material.encode(), hashlib.sha1).digest()).decode()
        with lock:
            events.append({"id": params.get("MessageSid", [""])[0], "body": params.get("Body", [""])[0],
                           "status": params.get("SmsStatus", [""])[0],
                           "simulated": self.headers.get("X-MIM-DevLab-Simulation") == "true",
                           "signed": hmac.compare_digest(expected, self.headers.get("X-Twilio-Signature", ""))})
            first = len(events) == 1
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


opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()), NoRedirect())


def request(method, path, body=None, expected=200, headers=None):
    headers = {**(headers or {}), "Origin": ORIGIN}
    if isinstance(body, dict):
        body = json.dumps(body).encode()
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(ORIGIN + path, data=body, headers=headers, method=method)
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
        "/tmp/devlab", "--listen", "127.0.0.1:8025", "--smtp", "127.0.0.1:1025", "--twilio", "",
        "--sendgrid", "", "--oursms", "", "--webhook", "", "--scoped-inbound-sms-policy-file", "/tmp/incoming-policy.json",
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


Path("/tmp/incoming-policy.json").write_text('{"targets":[]}', encoding="utf-8")
receiver = http.server.ThreadingHTTPServer(("127.0.0.1", 19080), Receiver)
threading.Thread(target=receiver.serve_forever, daemon=True).start()
application = None
try:
    with open("/tmp/application.log", "wb") as log:
        application = start_application(log)
        if MODE == "local":
            login()
            group = request("POST", "/api/v1/groups", {"name": "Synthetic incoming restart"}, expected=201)["id"]
            project = request("POST", f"/api/v1/groups/{group}/projects", {"name": "Restart project"}, expected=201)["id"]
            environment = request("GET", f"/api/v1/projects/{project}/environments")["environments"][0]["id"]
        else:
            environment = "__messagepit_legacy_environment__"
        Path("/tmp/incoming-policy.next").write_text(json.dumps({"targets": [{"environment_id": environment, "url": CALLBACK, "allowed_ips": ["127.0.0.1/32"]}]}), encoding="utf-8")
        os.replace("/tmp/incoming-policy.next", "/tmp/incoming-policy.json")
        result = request("POST", f"/api/v1/environments/{environment}/sms/incoming", {
            "from": "+15550001111", "to": "+15550002222", "body": "Synthetic incoming body",
            "account_id": "ACsynthetic", "callback_url": CALLBACK,
        }, expected=202)
        if not first_received.wait(5):
            raise AssertionError("The incoming event did not reach the receiver")
        application.kill()
        application.wait(timeout=10)
        application = None
        release_first.set()
        with sqlite3.connect("file:/tmp/devlab.db?mode=ro", uri=True) as database:
            row = database.execute("SELECT Events, Step FROM sms_callback_jobs WHERE RecordID = ?", (result["id"],)).fetchone()
            if not row or row[1] != 0 or KEY in str(row) or "Synthetic+incoming+body" not in str(row):
                raise AssertionError("The pending incoming event was not recorded correctly")
        for path in Path("/tmp").glob("devlab.db*"):
            if path.is_file() and KEY.encode() in path.read_bytes():
                raise AssertionError("The incoming signing key was written to the database")
        start = time.monotonic()
        application = start_application(log)
        deadline = time.monotonic() + 45
        while time.monotonic() < deadline:
            with lock:
                seen = list(events)
            if len(seen) >= 2:
                break
            time.sleep(.1)
        if len(seen) != 2 or any(item != {"id": result["id"], "body": "Synthetic incoming body", "status": "received", "simulated": True, "signed": True} for item in seen):
            raise AssertionError("Restart did not replay the same signed incoming event")
        if MODE == "local":
            login()
        deadline = time.monotonic() + 5
        while True:
            report = request("GET", f"/api/v1/environments/{environment}/sms/{result['id']}/callback")
            if report.get("state") == "completed":
                break
            if time.monotonic() > deadline:
                raise AssertionError("Recovered incoming callback report did not complete")
            time.sleep(.1)
        message = request("GET", f"/api/v1/environments/{environment}/sms/{result['id']}")
        if message.get("Direction") != "inbound" or len(report.get("attempts", [])) != 1 or any(value in json.dumps(report) for value in (KEY, CALLBACK, "Synthetic incoming body")):
            raise AssertionError("Incoming detail or content-free callback report was incorrect")
        with sqlite3.connect("file:/tmp/devlab.db?mode=ro", uri=True) as database:
            if database.execute("SELECT COUNT(*) FROM sms_callback_jobs").fetchone()[0] != 0:
                raise AssertionError("Completed incoming event remained in the queue")
        print(json.dumps({"result": "PASS", "mode": MODE, "checks": ["SIGKILL recovery", "signed incoming event", "at-least-once replay", "activity privacy", "key exclusion", "queue cleanup"], "recovery_seconds": round(time.monotonic() - start, 1)}))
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
