import base64
import http.cookiejar
import json
import os
import smtplib
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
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
for _ in range(110):
    request(direct, "POST", "http://127.0.0.1:8200/2010-04-01/Accounts/ACtest/Messages.json", sms, headers, 201)


def assertion(extra, succeeds):
    env = {"PATH": os.environ.get("PATH", "/usr/bin:/bin"), "MESSAGEPIT_URL": origin, "MESSAGEPIT_ENVIRONMENT_ID": envs[0],
           "MESSAGEPIT_CORRELATION_ID": "paged-run", "MESSAGEPIT_TOKEN": tokens[0]["secret"], "MESSAGEPIT_WAIT_SECONDS": "0"}
    env.update(extra)
    result = subprocess.run(["bash", "/assert.sh"], env=env, capture_output=True, text=True, timeout=45)
    if tokens[0]["secret"] in result.stdout + result.stderr:
        raise RuntimeError("synthetic assertion exposed a credential")
    if (result.returncode == 0) != succeeds:
        raise RuntimeError("synthetic assertion returned an unexpected result: " + result.stderr[-400:])


assertion({"MESSAGEPIT_EXPECT_EMAIL_SUBJECT": "Older expected message"}, True)
assertion({"MESSAGEPIT_EXPECT_EMAILS": "0", "MESSAGEPIT_EXPECT_SMS": "110"}, True)
assertion({"MESSAGEPIT_EXPECT_EMAIL_SUBJECT": "Other project only"}, False)
assertion({"MESSAGEPIT_EXPECT_EMAILS": "0", "MESSAGEPIT_EXPECT_NO_EMAILS": "1"}, False)
assertion({"MESSAGEPIT_ENVIRONMENT_ID": envs[1]}, False)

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

for base, token in zip(bases, tokens):
    for correlation in ("paged-run", "otp-mixed-run"):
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
print("PASS: paged assertions, mixed-channel OTP, cross-environment denial and cleanup")
