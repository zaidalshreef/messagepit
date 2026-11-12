"""Synthetic setup, TLS proxy and cleanup for the CI-helper image drill."""

import base64
from email.message import EmailMessage
import http.client
import http.cookiejar
import json
import smtplib
import ssl
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

ORIGIN = "http://127.0.0.1:8025"
CORRELATION = "ci-helper-synthetic"


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def client(cookies=False):
    handlers = [urllib.request.ProxyHandler({}), NoRedirect()]
    if cookies:
        handlers.append(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
    return urllib.request.build_opener(*handlers)


def request(opener, method, url, data=None, headers=None, expected=200):
    req = urllib.request.Request(url, data=data, headers=headers or {}, method=method)
    try:
        response = opener.open(req, timeout=10)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        status, body = response.status, response.read()
    if status != expected:
        raise RuntimeError(f"synthetic request returned HTTP {status}, expected {expected}")
    return json.loads(body) if body and 200 <= status < 300 else None


def admin_client(password):
    admin = client(cookies=True)
    for _ in range(150):
        try:
            request(admin, "GET", ORIGIN + "/readyz")
            break
        except (OSError, urllib.error.URLError):
            time.sleep(0.1)
    else:
        raise RuntimeError("application readiness timed out")
    form = urllib.parse.urlencode({"username": "admin", "password": password}).encode()
    request(admin, "POST", ORIGIN + "/auth/login", form,
            {"Origin": ORIGIN, "Content-Type": "application/x-www-form-urlencoded"}, 303)
    return admin


def admin_api(admin, method, path, payload=None, expected=200):
    headers = {"Origin": ORIGIN}
    body = None
    if payload is not None:
        body = json.dumps(payload).encode()
        headers["Content-Type"] = "application/json"
    return request(admin, method, ORIGIN + path, body, headers, expected)


def setup(settings):
    admin = admin_client(settings["password"])
    direct = client()
    group = admin_api(admin, "POST", "/api/v1/groups", {"name": "CI helper fixture"}, 201)["id"]
    projects = [admin_api(admin, "POST", f"/api/v1/groups/{group}/projects", {"name": name}, 201)["id"] for name in ("A", "B")]
    environments = [admin_api(admin, "GET", f"/api/v1/projects/{project}/environments")["environments"][0]["id"] for project in projects]
    tokens = [admin_api(admin, "POST", f"/api/v1/environments/{env}/tokens", {"name": "Synthetic CI", "role": "developer", "ttl_seconds": 3600}, 201) for env in environments]
    message = EmailMessage()
    message["From"], message["To"], message["Subject"] = "sender@example.test", "recipient@example.test", "Synthetic CI email"
    message["X-MessagePit-Correlation-ID"] = CORRELATION
    message.set_content("Synthetic private email and OTP 012345")
    with smtplib.SMTP("127.0.0.1", 1025, timeout=10) as smtp:
        smtp.login("mpt_" + tokens[0]["token"]["id"], tokens[0]["secret"])
        smtp.send_message(message)
    basic = base64.b64encode(("ACtest:" + tokens[0]["secret"]).encode()).decode()
    sms = urllib.parse.urlencode({"From": "+15550000001", "To": "+15550000002", "Body": "Synthetic private SMS 654321"}).encode()
    headers = {"Authorization": "Basic " + basic, "Content-Type": "application/x-www-form-urlencoded", "X-MessagePit-Correlation-ID": CORRELATION}
    request(direct, "POST", "http://127.0.0.1:8200/2010-04-01/Accounts/ACtest/Messages.json", sms, headers, 201)
    headers = {"Authorization": "Bearer " + tokens[0]["secret"], "Content-Type": "text/plain", "X-MessagePit-Correlation-ID": CORRELATION}
    request(direct, "POST", "http://127.0.0.1:8300/synthetic-ci", b"Synthetic private webhook", headers)
    return {"environments": environments, "tokens": tokens}


def cleanup(settings):
    admin = admin_client(settings["password"])
    for environment, token in zip(settings["environments"], settings["tokens"]):
        base = f"/api/v1/environments/{environment}"
        records = admin_api(admin, "GET", base + "/correlations/" + CORRELATION + "?limit=100")["records"]
        for record in records:
            admin_api(admin, "DELETE", base + "/" + record["kind"] + "/" + record["id"], expected=204)
        if admin_api(admin, "GET", base + "/correlations/" + CORRELATION + "?limit=100")["records"]:
            raise RuntimeError("synthetic captures remain")
        admin_api(admin, "DELETE", base + "/tokens/" + token["token"]["id"], expected=204)
    return {"cleanup": "PASS"}


class TLSProxy(BaseHTTPRequestHandler):
    def log_message(self, *_args):
        pass

    def forward(self):
        length = int(self.headers.get("Content-Length", "0"))
        body = self.rfile.read(length) if length else None
        headers = {key: value for key, value in self.headers.items() if key.lower() not in ("connection", "transfer-encoding")}
        connection = http.client.HTTPConnection("127.0.0.1", 8025, timeout=10)
        try:
            connection.request(self.command, self.path, body=body, headers=headers)
            response = connection.getresponse()
            data = response.read()
            self.send_response_only(response.status)
            for key, value in response.getheaders():
                if key.lower() not in ("connection", "transfer-encoding", "content-length"):
                    self.send_header(key, value)
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)
        finally:
            connection.close()

    do_GET = forward
    do_POST = forward
    do_DELETE = forward


if sys.argv[1] == "proxy":
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.load_cert_chain("/certs/server.crt", "/certs/server.key")
    server = ThreadingHTTPServer(("127.0.0.1", 9443), TLSProxy)
    server.socket = context.wrap_socket(server.socket, server_side=True)
    server.serve_forever()
elif sys.argv[1] in ("setup", "cleanup"):
    data = json.load(sys.stdin)
    print(json.dumps(setup(data) if sys.argv[1] == "setup" else cleanup(data)))
else:
    raise SystemExit("unknown fixture command")
