import base64
import http.cookiejar
import http.server
import json
import os
from pathlib import Path
import smtplib
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET
from email.message import EmailMessage

settings = json.load(sys.stdin)
origin = "http://127.0.0.1:8025"


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


admin = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()), NoRedirect())
direct = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())


def request(client, method, url, data=None, headers=None, expected=200):
    req = urllib.request.Request(url, data=data, headers=headers or {}, method=method)
    try:
        response = client.open(req, timeout=10)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        status, body = response.status, response.read()
    if status != expected:
        raise RuntimeError(f"synthetic request returned HTTP {status}, expected {expected}")
    return json.loads(body) if body and 200 <= status < 300 else None


def api(method, path, payload=None, expected=200):
    headers = {"Origin": origin}
    body = None
    if payload is not None:
        body = json.dumps(payload).encode()
        headers["Content-Type"] = "application/json"
    return request(admin, method, origin + path, body, headers, expected)


for _ in range(100):
    try:
        request(admin, "GET", origin + "/readyz")
        break
    except (OSError, urllib.error.URLError):
        time.sleep(0.2)
else:
    raise RuntimeError("application readiness timed out")

form = urllib.parse.urlencode({"username": "admin", "password": settings["password"]}).encode()
request(admin, "POST", origin + "/auth/login", form, {"Origin": origin, "Content-Type": "application/x-www-form-urlencoded"}, 303)
group = api("POST", "/api/v1/groups", {"name": "Paged correlation"}, 201)["id"]
projects = [api("POST", f"/api/v1/groups/{group}/projects", {"name": name}, 201)["id"] for name in ("A", "B")]
envs = [api("GET", f"/api/v1/projects/{project}/environments")["environments"][0]["id"] for project in projects]
bases = [f"/api/v1/environments/{env}" for env in envs]
tokens = [api("POST", base + "/tokens", {"name": "Synthetic client", "role": "developer", "ttl_seconds": 3600}, 201) for base in bases]
for token, subject in zip(tokens, ("Older expected message", "Other project only")):
    message = EmailMessage()
    message["From"], message["To"], message["Subject"] = "sender@example.test", "recipient@example.test", subject
    message["X-MessagePit-Correlation-ID"] = "paged-run"
    message.set_content("Synthetic message")
    with smtplib.SMTP("127.0.0.1", 1025, timeout=10) as smtp:
        smtp.login("mpt_" + token["token"]["id"], token["secret"])
        smtp.send_message(message)
time.sleep(0.02)
basic = base64.b64encode(("ACtest:" + tokens[0]["secret"]).encode()).decode()
sms = urllib.parse.urlencode({"From": "+15550000001", "To": "+15550000002", "Body": "Synthetic SMS"}).encode()
headers = {"Authorization": "Basic " + basic, "Content-Type": "application/x-www-form-urlencoded", "X-MessagePit-Correlation-ID": "paged-run"}
for _ in range(1105):
    request(direct, "POST", "http://127.0.0.1:8200/2010-04-01/Accounts/ACtest/Messages.json", sms, headers, 201)


def assertion(extra, succeeds):
    env = {"PATH": os.environ.get("PATH", "/usr/bin:/bin"), "MESSAGEPIT_URL": origin, "MESSAGEPIT_ENVIRONMENT_ID": envs[0],
           "MESSAGEPIT_CORRELATION_ID": "paged-run", "MESSAGEPIT_TOKEN": tokens[0]["secret"], "MESSAGEPIT_WAIT_SECONDS": "0"}
    env.update(extra)
    result = subprocess.run(["bash", "/assert.sh"], env=env, capture_output=True, text=True, timeout=45)
    if any(value in result.stdout + result.stderr for value in (tokens[0]["secret"], "Synthetic SMS", "Older expected message")):
        raise RuntimeError("synthetic assertion exposed a credential or captured content")
    if (result.returncode == 0) != succeeds:
        raise RuntimeError("synthetic assertion returned an unexpected result: " + result.stderr[-400:])


assertion({"MESSAGEPIT_EXPECT_EMAIL_SUBJECT": "Older expected message"}, True)
assertion({"MESSAGEPIT_EXPECT_EMAILS": "0", "MESSAGEPIT_EXPECT_SMS": "1105"}, True)
assertion({"MESSAGEPIT_EXPECT_EMAIL_SUBJECT": "Other project only"}, False)
assertion({"MESSAGEPIT_EXPECT_EMAILS": "0", "MESSAGEPIT_EXPECT_NO_EMAILS": "1"}, False)
assertion({"MESSAGEPIT_EXPECT_NO_WEBHOOKS": "1"}, True)
assertion({"MESSAGEPIT_ENVIRONMENT_ID": envs[1]}, False)

# Exercise a complete CI-style result for the three captured channels. Reports
# are inspected inside the isolated client and never contain captured payloads.
report_run = "junit-runtime-run"
message = EmailMessage()
message["From"], message["To"], message["Subject"] = "sender@example.test", "recipient@example.test", "Synthetic report email"
message["X-MessagePit-Correlation-ID"] = report_run
message.set_content("Synthetic report body with OTP 123456")
with smtplib.SMTP("127.0.0.1", 1025, timeout=10) as smtp:
    smtp.login("mpt_" + tokens[0]["token"]["id"], tokens[0]["secret"])
    smtp.send_message(message)
report_headers = dict(headers)
report_headers["X-MessagePit-Correlation-ID"] = report_run
request(direct, "POST", "http://127.0.0.1:8200/2010-04-01/Accounts/ACtest/Messages.json", sms, report_headers, 201)
hook_headers = {"Authorization": "Bearer " + tokens[0]["secret"], "Content-Type": "text/plain", "X-MessagePit-Correlation-ID": report_run}
request(direct, "POST", "http://127.0.0.1:8300/synthetic-report", b"Synthetic report webhook", hook_headers)
with tempfile.TemporaryDirectory(prefix="junit-ci-", dir="/tmp") as directory:
    for name, extra, expected_state in (
        ("success", {"MESSAGEPIT_EXPECT_EMAIL_BODY": "OTP 123456", "MESSAGEPIT_EXPECT_SMS": "1", "MESSAGEPIT_EXPECT_WEBHOOKS": "1"}, "pass"),
        ("forbidden", {"MESSAGEPIT_EXPECT_EMAILS": "0", "MESSAGEPIT_EXPECT_NO_SMS": "1"}, "failure"),
        ("other-environment", {"MESSAGEPIT_ENVIRONMENT_ID": envs[1]}, "error"),
    ):
        report = Path(directory) / (name + ".xml")
        env = {"PATH": os.environ.get("PATH", "/usr/bin:/bin"), "MESSAGEPIT_URL": origin, "MESSAGEPIT_ENVIRONMENT_ID": envs[0],
               "MESSAGEPIT_CORRELATION_ID": report_run, "MESSAGEPIT_TOKEN": tokens[0]["secret"], "MESSAGEPIT_WAIT_SECONDS": "0",
               "MESSAGEPIT_JUNIT_REPORT": str(report), "MESSAGEPIT_JUNIT_NAME": name}
        env.update(extra)
        result = subprocess.run(["bash", "/assert.sh"], env=env, capture_output=True, text=True, timeout=30)
        if (result.returncode == 0) != (expected_state == "pass"):
            raise RuntimeError("CI-style assertion returned an unexpected exit")
        data = report.read_text()
        suite = ET.fromstring(data).find("testsuite")
        case = suite.find("testcase") if suite is not None else None
        if case is None or case.get("name") != name or (case.find("failure") is not None) != (expected_state == "failure") or (case.find("error") is not None) != (expected_state == "error"):
            raise RuntimeError("CI-style report contained an unexpected result")
        if report.stat().st_mode & 0o777 != 0o600:
            raise RuntimeError("CI-style report permissions were unsafe")
        for sensitive in (tokens[0]["secret"], tokens[1]["secret"], settings["password"], "123456", "Synthetic report", report_run, envs[0], "recipient@example.test"):
            if sensitive in data or sensitive in result.stdout + result.stderr:
                raise RuntimeError("CI-style report or output disclosed synthetic data")

# Return the first empty correlation snapshot only after a real Twilio capture
# has been created and deleted. The helper must still reject the absence claim.
transient = "transient-runtime-run"
fixture_errors = []


class CaptureBetweenPolls(http.server.BaseHTTPRequestHandler):
    handled = False

    def log_message(self, *_args):
        pass

    def forward(self):
        try:
            headers = {key: value for key, value in self.headers.items() if key.lower() == "authorization"}
            req = urllib.request.Request(origin + self.path, headers=headers, method=self.command)
            try:
                response = direct.open(req, timeout=10)
            except urllib.error.HTTPError as error:
                response = error
            with response:
                status, body = response.status, response.read()
            if self.command == "GET" and urllib.parse.urlsplit(self.path).path == bases[0] + "/correlations/" + transient and not self.handled:
                type(self).handled = True
                transient_headers = dict(headers_for_sms)
                transient_headers["X-MessagePit-Correlation-ID"] = transient
                captured = request(direct, "POST", "http://127.0.0.1:8200/2010-04-01/Accounts/ACtest/Messages.json", sms, transient_headers, 201)
                api("DELETE", bases[0] + "/sms/" + captured["sid"], expected=204)
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        except Exception as error:
            fixture_errors.append(type(error).__name__)
            self.send_error(500)

    do_GET = forward
    do_POST = forward
    do_DELETE = forward


headers_for_sms = dict(headers)
proxy = http.server.ThreadingHTTPServer(("127.0.0.1", 0), CaptureBetweenPolls)
thread = threading.Thread(target=proxy.serve_forever, daemon=True)
thread.start()
try:
    env = {"PATH": os.environ.get("PATH", "/usr/bin:/bin"), "MESSAGEPIT_URL": f"http://127.0.0.1:{proxy.server_port}",
           "MESSAGEPIT_ENVIRONMENT_ID": envs[0], "MESSAGEPIT_CORRELATION_ID": transient,
           "MESSAGEPIT_TOKEN": tokens[0]["secret"], "MESSAGEPIT_WAIT_SECONDS": "1",
           "MESSAGEPIT_EXPECT_EMAILS": "0", "MESSAGEPIT_EXPECT_NO_SMS": "1"}
    result = subprocess.run(["bash", "/assert.sh"], env=env, capture_output=True, text=True, timeout=30)
    output = result.stdout + result.stderr
    if result.returncode == 0 or "Unexpected captures in forbidden channels: sms" not in output or tokens[0]["secret"] in output or "Synthetic SMS" in output:
        raise RuntimeError("transient SMS absence check did not fail safely")
    if fixture_errors or not CaptureBetweenPolls.handled:
        raise RuntimeError("transient capture fixture did not complete")
finally:
    proxy.shutdown()
    proxy.server_close()
    thread.join(timeout=5)

message = EmailMessage()
message["From"], message["To"], message["Subject"] = "sender@example.test", "recipient@example.test", "Synthetic OTP"
message["X-MessagePit-Correlation-ID"] = "otp-mixed-run"
message.set_content("Your verification code is 445566")
with smtplib.SMTP("127.0.0.1", 1025, timeout=10) as smtp:
    smtp.login("mpt_" + tokens[0]["token"]["id"], tokens[0]["secret"])
    smtp.send_message(message)
headers["X-MessagePit-Correlation-ID"] = "otp-mixed-run"
for _ in range(110):
    request(direct, "POST", "http://127.0.0.1:8200/2010-04-01/Accounts/ACtest/Messages.json", sms, headers, 201)
bearer = {"Authorization": "Bearer " + tokens[0]["secret"]}
code = request(direct, "GET", origin + bases[0] + "/correlations/otp-mixed-run/otp?kind=messages", headers=bearer)
if code.get("code") != "445566":
    raise RuntimeError("mixed-channel OTP lookup did not return the synthetic code")
request(direct, "GET", origin + bases[1] + "/correlations/otp-mixed-run/otp?kind=messages", headers=bearer, expected=404)

# The code remains reachable when more than one page of the same channel
# belongs to the run, and a later conflicting code makes the result ambiguous.
headers["X-MessagePit-Correlation-ID"] = "otp-paged-run"
paged_code = urllib.parse.urlencode({"From": "+15550000001", "To": "+15550000002", "Body": "OTP: 314159"}).encode()
request(direct, "POST", "http://127.0.0.1:8200/2010-04-01/Accounts/ACtest/Messages.json", paged_code, headers, 201)
time.sleep(0.02)
for _ in range(125):
    request(direct, "POST", "http://127.0.0.1:8200/2010-04-01/Accounts/ACtest/Messages.json", sms, headers, 201)
code = request(direct, "GET", origin + bases[0] + "/correlations/otp-paged-run/otp?kind=sms", headers=bearer)
if code.get("code") != "314159":
    raise RuntimeError("paged OTP lookup did not return the synthetic code")
request(direct, "GET", origin + bases[1] + "/correlations/otp-paged-run/otp?kind=sms", headers=bearer, expected=404)
conflicting_code = urllib.parse.urlencode({"From": "+15550000001", "To": "+15550000002", "Body": "OTP: 271828"}).encode()
request(direct, "POST", "http://127.0.0.1:8200/2010-04-01/Accounts/ACtest/Messages.json", conflicting_code, headers, 201)
request(direct, "GET", origin + bases[0] + "/correlations/otp-paged-run/otp?kind=sms", headers=bearer, expected=409)

for base, token in zip(bases, tokens):
    for correlation in ("paged-run", "otp-mixed-run", "otp-paged-run", report_run):
        records = []
        cursor = ""
        while True:
            path = base + "/correlations/" + correlation + "?limit=100"
            if cursor:
                path += "&cursor=" + urllib.parse.quote(cursor, safe="")
            page = api("GET", path)
            records.extend(page["records"])
            cursor = page.get("next_cursor", "")
            if not cursor:
                break
        for record in records:
            api("DELETE", base + "/" + record["kind"] + "/" + record["id"], expected=204)
        if api("GET", base + "/correlations/" + correlation + "?limit=100")["records"]:
            raise RuntimeError("synthetic captures remain")
    api("DELETE", base + "/tokens/" + token["token"]["id"], expected=204)
print("PASS: paged assertions, three-channel JUnit reports, transient-capture rejection, mixed-channel and paged OTP, cross-environment denial and cleanup")
