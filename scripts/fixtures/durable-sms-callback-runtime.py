#!/usr/bin/env python3
"""Exercise callback recovery after killing an isolated synthetic application."""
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

MODE = os.environ.get("DEVLAB_CALLBACK_RESTART_FIXTURE")
if MODE not in ("open", "local") or os.environ.get("MP_DATABASE") != "/tmp/devlab.db":
    raise SystemExit("Refusing to run outside the disposable callback fixture")
with open("/proc/mounts", encoding="utf-8") as mounts:
    if not any(line.split()[1:3] == ["/tmp", "tmpfs"] for line in mounts):
        raise SystemExit("The callback fixture needs a disposable tmpfs")

ORIGIN = "http://127.0.0.1:8025"
CALLBACK = "http://127.0.0.1:19080/status"
state = {"key": "", "events": []}
lock = threading.Lock()
first_received = threading.Event()
release_first = threading.Event()


class Receiver(http.server.BaseHTTPRequestHandler):
    def log_message(self, *_args):
        pass

    def do_POST(self):
        if self.path != "/status":
            self.send_error(404)
            return
        body = self.rfile.read(int(self.headers.get("Content-Length", "0")))
        params = urllib.parse.parse_qs(body.decode(), keep_blank_values=True)
        material = CALLBACK + "".join(key + params[key][0] for key in sorted(params))
        with lock:
            expected = base64.b64encode(hmac.new(state["key"].encode(), material.encode(), hashlib.sha1).digest()).decode()
            state["events"].append({"status": params.get("MessageStatus", [""])[0],
                                    "signed": hmac.compare_digest(expected, self.headers.get("X-Twilio-Signature", ""))})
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


def start_application(log):
    process = subprocess.Popen([
        "/tmp/devlab", "--listen", "127.0.0.1:8025", "--smtp", "127.0.0.1:1025",
        "--twilio", "127.0.0.1:8248", "--sendgrid", "", "--oursms", "", "--webhook", "",
        "--scoped-callback-policy-file", "/tmp/policy.json", "--twilio-callback-delay", "1s",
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


Path("/tmp/policy.json").write_text('{"targets":[]}', encoding="utf-8")
receiver = http.server.ThreadingHTTPServer(("127.0.0.1", 19080), Receiver)
threading.Thread(target=receiver.serve_forever, daemon=True).start()
application = None
try:
    with open("/tmp/application.log", "wb") as log:
        application = start_application(log)
        if MODE == "local":
            login = urllib.parse.urlencode({"username": "admin", "password": os.environ["MP_LOCAL_ADMIN_PASSWORD"]}).encode()
            request("POST", "/auth/login", login, expected=303, headers={"Content-Type": "application/x-www-form-urlencoded"})
            group = request("POST", "/api/v1/groups", {"name": "Synthetic callback restart"}, expected=201)["id"]
            project = request("POST", f"/api/v1/groups/{group}/projects", {"name": "Restart project"}, expected=201)["id"]
            environment = request("GET", f"/api/v1/projects/{project}/environments")["environments"][0]["id"]
            token = request("POST", f"/api/v1/environments/{environment}/tokens", {"name": "Restart sender", "role": "developer", "ttl_seconds": 3600}, expected=201)
            key = token["secret"]
        else:
            environment = "__messagepit_legacy_environment__"
            key = os.environ["MP_TWILIO_AUTH_TOKEN"]
        state["key"] = key
        Path("/tmp/policy.next").write_text(json.dumps({"targets": [{"environment_id": environment, "url": CALLBACK, "allowed_ips": ["127.0.0.1/32"]}]}), encoding="utf-8")
        os.replace("/tmp/policy.next", "/tmp/policy.json")
        form = urllib.parse.urlencode({"From": "+15550001111", "To": "+15552223333", "Body": "Synthetic private body", "StatusCallback": CALLBACK}).encode()
        headers = {"Content-Type": "application/x-www-form-urlencoded"}
        if MODE == "local":
            headers["Authorization"] = "Basic " + base64.b64encode(("ACsynthetic:" + key).encode()).decode()
        result = request("POST", "/2010-04-01/Accounts/ACsynthetic/Messages.json", form, expected=201, headers=headers, origin="http://127.0.0.1:8248")
        if not first_received.wait(5):
            raise AssertionError("The first callback did not reach the receiver")
        application.kill()
        application.wait(timeout=10)
        application = None
        release_first.set()
        with sqlite3.connect("file:/tmp/devlab.db?mode=ro", uri=True) as database:
            row = database.execute("SELECT TokenID, CallbackURL, Events, Step FROM sms_callback_jobs WHERE RecordID = ?", (result["sid"],)).fetchone()
            if not row or row[3] != 0 or key in str(row) or "Synthetic private body" in str(row):
                raise AssertionError("The interrupted callback was missing or retained private input")
        for path in Path("/tmp").glob("devlab.db*"):
            if path.is_file() and key.encode() in path.read_bytes():
                raise AssertionError("The callback credential was written to the database")
        start = time.monotonic()
        application = start_application(log)
        deadline = time.monotonic() + 45
        while time.monotonic() < deadline:
            with lock:
                events = list(state["events"])
            if len(events) >= 4:
                break
            time.sleep(.1)
        if [event["status"] for event in events] != ["queued", "queued", "sent", "delivered"] or not all(event["signed"] for event in events):
            raise AssertionError("Restart did not preserve signed, ordered at-least-once callbacks")
        deadline = time.monotonic() + 5
        while True:
            if MODE == "local":
                login = urllib.parse.urlencode({"username": "admin", "password": os.environ["MP_LOCAL_ADMIN_PASSWORD"]}).encode()
                request("POST", "/auth/login", login, expected=303, headers={"Content-Type": "application/x-www-form-urlencoded"})
            report = request("GET", f"/api/v1/environments/{environment}/sms/{result['sid']}/callback")
            if report.get("state") == "completed":
                break
            if time.monotonic() > deadline:
                raise AssertionError("Recovered callback report did not complete")
            time.sleep(.1)
        if len(report.get("attempts", [])) != 3 or key in json.dumps(report) or CALLBACK in json.dumps(report):
            raise AssertionError("Callback report is incomplete or reveals private input")
        with sqlite3.connect("file:/tmp/devlab.db?mode=ro", uri=True) as database:
            if database.execute("SELECT COUNT(*) FROM sms_callback_jobs").fetchone()[0] != 0:
                raise AssertionError("Completed callback remained in the queue")
        print(json.dumps({"result": "PASS", "mode": MODE, "checks": ["SIGKILL recovery", "signed events", "at-least-once replay", "report", "secret exclusion", "queue cleanup"], "recovery_seconds": round(time.monotonic() - start, 1)}))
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
