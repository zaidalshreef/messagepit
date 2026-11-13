#!/usr/bin/env python3
"""Exercise only the documented, disposable local-account capture fixture."""

import base64
import http.cookiejar
import json
import os
import smtplib
import socket
import urllib.error
import urllib.parse
import urllib.request

ORIGIN = "http://127.0.0.1:8065"
PASSWORD = "synthetic-inflight-admin-password"


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def request(opener, method, url, body=None, headers=None):
    req = urllib.request.Request(url, data=body, headers=headers or {}, method=method)
    try:
        response = opener.open(req, timeout=10)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        return response.status, response.read()


def check(condition, message):
    if not condition:
        raise RuntimeError(message)


def main():
    check(os.environ.get("MIM_DEVLAB_INFLIGHT_TEST") == "1", "This fixture requires an explicitly enabled disposable instance.")
    admin = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()), NoRedirect())
    form = urllib.parse.urlencode({"username": "admin", "password": PASSWORD, "return_to": "/groups"}).encode()
    status, _ = request(admin, "POST", ORIGIN + "/auth/login", form, {"Origin": ORIGIN, "Content-Type": "application/x-www-form-urlencoded"})
    check(status == 303, "Synthetic administrator sign-in failed.")

    def api(method, endpoint, data=None, expected=200):
        headers = {"Origin": ORIGIN}
        body = None
        if data is not None:
            body = json.dumps(data).encode()
            headers["Content-Type"] = "application/json"
        status, response = request(admin, method, ORIGIN + endpoint, body, headers)
        check(status == expected, f"Synthetic API request returned HTTP {status}, expected {expected}.")
        return json.loads(response) if response else None

    groups = api("GET", "/api/v1/groups")["groups"]
    check(len(groups) == 1 and groups[0]["id"] == "__messagepit_legacy_group__", "The test database is not fresh.")
    group = api("POST", "/api/v1/groups", {"name": "Synthetic in-flight fixture"}, 201)["id"]
    projects = [api("POST", f"/api/v1/groups/{group}/projects", {"name": name}, 201)["id"] for name in ("A", "B")]
    envs = [api("GET", f"/api/v1/projects/{project}/environments")["environments"][0]["id"] for project in projects]
    bases = [f"/api/v1/environments/{env}" for env in envs]

    def issue():
        return api("POST", bases[0] + "/tokens", {"name": "synthetic", "role": "developer", "ttl_seconds": 3600}, 201)

    def revoke(issued):
        api("DELETE", bases[0] + "/tokens/" + issued["token"]["id"], expected=204)

    def count(base, kind):
        return len(api("GET", base + "/" + kind)["messages"])

    mail = json.dumps({"from": {"email": "sender@example.test"}, "subject": "Synthetic", "personalizations": [{"to": [{"email": "qa@example.test"}]}], "content": [{"type": "text/plain", "value": "Synthetic body"}]}).encode()
    sms = urllib.parse.urlencode({"From": "+15550000001", "To": "+15550000002", "Body": "Synthetic body"}).encode()
    batch = json.dumps({"src": "MIM", "dests": ["+15550000001", "+15550000002"], "body": "Synthetic body"}).encode()
    adapters = [
        ("SendGrid", 8165, "/v3/mail/send", mail, "application/json", False, 202, "messages", 1),
        ("Twilio", 8265, "/2010-04-01/Accounts/ACtest/Messages.json", sms, "application/x-www-form-urlencoded", True, 201, "sms", 1),
        ("OurSMS", 8266, "/msgs/sms", batch, "application/json", False, 202, "sms", 2),
        ("Webhook", 8365, "/capture", b"Synthetic body", "text/plain", False, 200, "webhooks", 1),
    ]

    def authorization(secret, basic):
        if basic:
            encoded = base64.b64encode(("ACtest:" + secret).encode()).decode()
            return "Basic " + encoded
        return "Bearer " + secret

    def response_head(reader):
        line = reader.readline(8192)
        parts = line.split()
        check(len(parts) >= 2 and parts[0].startswith(b"HTTP/"), "Capture listener returned an invalid HTTP response.")
        status = int(parts[1])
        for _ in range(100):
            line = reader.readline(8192)
            if line == b"\r\n":
                return status
            check(line and len(line) < 8192, "Capture listener returned invalid headers.")
        raise RuntimeError("Capture listener returned too many headers.")

    for label, port, endpoint, body, content_type, basic, expected, kind, amount in adapters:
        active = issue()
        before = count(bases[0], kind)
        headers = {"Authorization": authorization(active["secret"], basic), "Content-Type": content_type}
        status, _ = request(urllib.request.build_opener(), "POST", f"http://127.0.0.1:{port}{endpoint}", body, headers)
        check(status == expected and count(bases[0], kind) == before + amount, f"{label} active capture failed.")

        pending = issue()
        before = count(bases[0], kind)
        with socket.create_connection(("127.0.0.1", port), timeout=10) as connection:
            connection.settimeout(10)
            reader = connection.makefile("rb")
            header = (f"POST {endpoint} HTTP/1.1\r\nHost: 127.0.0.1:{port}\r\n"
                      f"Authorization: {authorization(pending['secret'], basic)}\r\n"
                      f"Content-Type: {content_type}\r\nContent-Length: {len(body)}\r\n"
                      "Expect: 100-continue\r\nConnection: close\r\n\r\n")
            connection.sendall(header.encode())
            # Go sends 100 Continue only when the authenticated handler starts reading.
            check(response_head(reader) == 100, f"{label} did not begin its authenticated body read.")
            connection.sendall(body[:1])
            revoke(pending)
            connection.sendall(body[1:])
            check(response_head(reader) == 401, f"{label} accepted a revoked in-flight credential.")
            reader.close()
        check(count(bases[0], kind) == before and count(bases[1], kind) == 0, f"{label} stored a rejected or cross-project capture.")
        print(f"PASS: {label} active capture and in-flight revocation")

    message = b"From: sender@example.test\r\nTo: qa@example.test\r\nSubject: Synthetic\r\n\r\nSynthetic body\r\n"
    active = issue()
    before = count(bases[0], "messages")
    with smtplib.SMTP("127.0.0.1", 1065, timeout=10) as smtp:
        smtp.login("mpt_" + active["token"]["id"], active["secret"])
        smtp.sendmail("sender@example.test", ["qa@example.test"], message)
    check(count(bases[0], "messages") == before + 1, "SMTP active capture failed.")
    pending = issue()
    before = count(bases[0], "messages")
    with smtplib.SMTP("127.0.0.1", 1065, timeout=10) as smtp:
        smtp.login("mpt_" + pending["token"]["id"], pending["secret"])
        check(smtp.mail("sender@example.test")[0] == 250, "SMTP sender was rejected.")
        check(smtp.rcpt("qa@example.test")[0] == 250, "SMTP recipient was rejected.")
        check(smtp.docmd("DATA")[0] == 354, "SMTP DATA did not start.")
        smtp.send(message)
        revoke(pending)
        smtp.send(b".\r\n")
        code, _ = smtp.getreply()
        check(400 <= code < 600, "SMTP accepted a revoked in-flight credential.")
    check(count(bases[0], "messages") == before and count(bases[1], "messages") == 0, "SMTP stored a rejected or cross-project capture.")
    print("PASS: SMTP active capture and revocation during DATA")


if __name__ == "__main__":
    main()
