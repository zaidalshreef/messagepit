#!/usr/bin/env python3
"""Exercise SMTP category capture only in an empty disposable workspace."""

import http.cookiejar
import http.server
import json
import os
import queue
import smtplib
import sqlite3
import ssl
import threading
import urllib.error
import urllib.parse
import urllib.request

MODE = os.environ.get("MIM_DEVLAB_SMTP_CATEGORY_FIXTURE")
TLS_MODE = os.environ.get("MIM_DEVLAB_SMTP_CATEGORY_TLS", "none")
CHECK_EVENTS = os.environ.get("MIM_DEVLAB_SMTP_CATEGORY_EVENTS") == "1"
DATABASE = "/tmp/devlab.db"
ORIGIN = "http://127.0.0.1:8025"
if MODE not in ("standalone", "open", "local") or TLS_MODE not in ("none", "starttls", "implicit"):
    raise SystemExit("Refusing to run outside the disposable SMTP category fixture")
if os.environ.get("MP_DATABASE") != DATABASE:
    raise SystemExit("The fixture database must be disposable")
if MODE == "open" and os.environ.get("MP_OPEN_WORKSPACE") != "true":
    raise SystemExit("The open-workspace fixture is not configured")
if MODE == "local" and os.environ.get("MP_LOCAL_AUTH") != "true":
    raise SystemExit("The local-account fixture is not configured")
if CHECK_EVENTS and (MODE != "standalone" or os.environ.get("MP_EMAIL_WEBHOOK_URL") != "http://127.0.0.1:19090/events"):
    raise SystemExit("Event checks require the synthetic local receiver")
with open("/proc/mounts", encoding="utf-8") as mounts:
    if not any(line.split()[1:3] == ["/tmp", "tmpfs"] for line in mounts):
        raise SystemExit("The fixture database must be on a disposable tmpfs")
with sqlite3.connect(DATABASE, timeout=10) as db:
    if db.execute("SELECT COUNT(*) FROM mailbox").fetchone()[0]:
        raise SystemExit("Refusing to use a nonempty fixture mailbox")


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


admin = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()), NoRedirect())


def request(method, path, body=None, content_type=None):
    origin = os.environ.get("MP_LOCAL_PUBLIC_URL", ORIGIN) if MODE == "local" else ORIGIN
    headers = {"Origin": origin}
    if MODE == "local":
        headers["Host"] = urllib.parse.urlparse(origin).netloc
    if isinstance(body, dict):
        body = json.dumps(body).encode()
        headers["Content-Type"] = "application/json"
    elif content_type:
        headers["Content-Type"] = content_type
    req = urllib.request.Request(ORIGIN + path, data=body, headers=headers, method=method)
    try:
        response = admin.open(req, timeout=15)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        return response.status, response.read()


def api(method, path, body=None, expected=200):
    status, data = request(method, path, body)
    if status != expected:
        raise AssertionError(f"Synthetic API {method} returned {status}, expected {expected}")
    return json.loads(data) if data else None


if MODE == "local":
    login = urllib.parse.urlencode({"username": "admin", "password": os.environ["MP_LOCAL_ADMIN_PASSWORD"]}).encode()
    status, _ = request("POST", "/auth/login", login, content_type="application/x-www-form-urlencoded")
    if status != 303:
        raise AssertionError("Synthetic administrator sign-in failed")

token = None
other = None
if MODE != "standalone":
    group = api("POST", "/api/v1/groups", {"name": "SMTP category fixture"}, expected=201)["id"]
    names = ("SMTP category project", "Other project") if MODE == "local" else ("Other project",)
    projects = [api("POST", f"/api/v1/groups/{group}/projects", {"name": name}, expected=201)["id"] for name in names]
    envs = [api("GET", f"/api/v1/projects/{project}/environments")["environments"][0]["id"] for project in projects]
    if MODE == "local":
        base = f"/api/v1/environments/{envs[0]}"
        other = f"/api/v1/environments/{envs[1]}"
        token = api("POST", base + "/tokens", {"name": "SMTP writer", "role": "developer", "ttl_seconds": 3600}, expected=201)
        viewer = api("POST", base + "/tokens", {"name": "SMTP viewer", "role": "viewer", "ttl_seconds": 3600}, expected=201)
    else:
        base = "/api/v1/environments/__messagepit_legacy_environment__"
        other = f"/api/v1/environments/{envs[0]}"
else:
    base = "/api/v1"


def connect():
    if TLS_MODE == "implicit":
        return smtplib.SMTP_SSL("127.0.0.1", 1025, timeout=15, context=ssl.create_default_context(cafile="/fixtures/cert.pem"))
    smtp = smtplib.SMTP("127.0.0.1", 1025, timeout=15)
    if TLS_MODE == "starttls":
        smtp.starttls(context=ssl.create_default_context(cafile="/fixtures/cert.pem"))
    return smtp


def email(subject, headers):
    return (f"From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: {subject}\r\n"
            "Content-Type: text/plain; charset=utf-8\r\n" + headers + "\r\nSynthetic body\r\n").encode("utf-8")


if token:
    try:
        with connect() as smtp:
            smtp.login("mpt_" + viewer["token"]["id"], viewer["secret"])
    except smtplib.SMTPAuthenticationError:
        pass
    else:
        raise AssertionError("Viewer credential authenticated for SMTP writing")

messages = (
    ("Synthetic SMTP single category", 'X-SMTPAPI: {"category":"smtp-single","unique_args":{"flow":"smtp-single"}}\r\n'),
    ("Synthetic SMTP categories", 'X-PM-Tag: browser-QA\r\nX-SMTPAPI: {"category":\r\n ["browser-QA","browser-qa","مرحبا <literal>"],"unique_args":{"flow":"smtp-list"}}\r\n'),
    ("Synthetic SMTP unavailable categories", 'X-PM-Tag: preserved\r\nX-SMTPAPI: {"category":["duplicate","duplicate"],"unique_args":{"flow":"smtp-invalid"}}\r\n'),
)
events = queue.Queue()
receiver = None
if CHECK_EVENTS:
    class Handler(http.server.BaseHTTPRequestHandler):
        def do_POST(self):
            if self.path != "/events":
                self.send_error(404)
                return
            body = self.rfile.read(int(self.headers.get("Content-Length", "0")))
            for event in json.loads(body):
                events.put(event)
            self.send_response(200)
            self.end_headers()

        def log_message(self, *_args):
            pass

    receiver = http.server.ThreadingHTTPServer(("127.0.0.1", 19090), Handler)
    threading.Thread(target=receiver.serve_forever, daemon=True).start()
with connect() as smtp:
    if token:
        smtp.login("mpt_" + token["token"]["id"], token["secret"])
    for subject, headers in messages:
        if smtp.sendmail("sender@example.test", ["recipient@example.test"], email(subject, headers)):
            raise AssertionError("SMTP did not accept the synthetic recipient")
    if token:
        api("DELETE", base + "/tokens/" + token["token"]["id"], expected=204)
        try:
            smtp.sendmail("sender@example.test", ["recipient@example.test"], email("Revoked SMTP", messages[0][1]))
        except smtplib.SMTPException:
            pass
        else:
            raise AssertionError("Revoked credential wrote another SMTP message")

if receiver:
    try:
        received = [events.get(timeout=10) for _ in range(6)]
        categories = {"smtp-single": "smtp-single", "smtp-list": ["browser-QA", "browser-qa", "مرحبا <literal>"],
                      "smtp-invalid": ["duplicate", "duplicate"]}
        for flow, expected in categories.items():
            selected = [event for event in received if event.get("flow") == flow]
            if len(selected) != 2 or any(event.get("category") != expected for event in selected):
                raise AssertionError("SMTP category event shape or arguments changed")
    finally:
        receiver.shutdown()
        receiver.server_close()

records = api("GET", base + "/messages")["messages"]
by_subject = {record["Subject"]: record for record in records}
if set(by_subject) != {item[0] for item in messages}:
    raise AssertionError("Unexpected messages were captured")
if other and api("GET", other + "/messages")["messages"]:
    raise AssertionError("SMTP categories crossed environments")
expected_tags = {
    "Synthetic SMTP single category": {"smtp-single"},
    "Synthetic SMTP categories": {"browser-QA", "browser-qa", "مرحبا <literal>"},
    "Synthetic SMTP unavailable categories": {"preserved"},
}
for subject, record in by_subject.items():
    item = f"/api/v1/message/{record['ID']}" if MODE == "standalone" else f"{base}/messages/{record['ID']}"
    detail = api("GET", item)
    status, raw = request("GET", item + "/raw?dl=1")
    if status != 200 or b"x-smtpapi:" not in raw.lower():
        raise AssertionError("Original category header was not preserved")
    if set(detail.get("Tags", [])) != expected_tags[subject]:
        raise AssertionError("SMTP categories were not mapped to the expected tags")
    if bool(detail.get("CaptureTagsUnavailable")) != subject.endswith("unavailable categories"):
        raise AssertionError("SMTP category availability was incorrect")

if MODE != "standalone":
    query = urllib.parse.urlencode({"tag": "browser-QA"})
    found = api("GET", base + "/messages-by-tag?" + query)["messages"]
    if len(found) != 1 or found[0]["Subject"] != "Synthetic SMTP categories":
        raise AssertionError("SMTP category tag was not filterable")
    if api("GET", other + "/messages-by-tag?" + query)["messages"]:
        raise AssertionError("Category tag search crossed environments")
print(f"PASS: {MODE} {TLS_MODE} SMTP categories, exact filter, fallback, raw headers and isolation" +
      (", simulated category events" if CHECK_EVENTS else ""))
