#!/usr/bin/env python3
"""Exercise rejected SMTP DATA on a disposable loopback-only DevLab instance."""

import http.cookiejar
import json
import os
import smtplib
import sqlite3
import urllib.error
import urllib.parse
import urllib.request


MODE = os.environ.get("MIM_DEVLAB_SMTP_RECOVERY_FIXTURE")
DATABASE = f"/state/{MODE}.db"
ORIGIN = "http://127.0.0.1:8025"
if MODE not in ("standalone", "open", "auth") or os.environ.get("MP_DATABASE") != DATABASE:
    raise SystemExit("Refusing to run outside the disposable SMTP recovery fixture")
if (MODE == "open" and os.environ.get("MP_OPEN_WORKSPACE") != "true") or (
    MODE == "auth" and os.environ.get("MP_LOCAL_AUTH") != "true"
):
    raise SystemExit("The fixture workspace mode does not match the requested test")


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def client():
    return urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()), NoRedirect())


def request(opener, method, path, body=None, token=None, content_type=None):
    headers = {"Origin": ORIGIN}
    if token:
        headers["Authorization"] = "Bearer " + token
    if isinstance(body, dict):
        body = json.dumps(body).encode()
        headers["Content-Type"] = "application/json"
    elif content_type:
        headers["Content-Type"] = content_type
    req = urllib.request.Request(ORIGIN + path, data=body, headers=headers, method=method)
    try:
        response = opener.open(req, timeout=15)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        return response.status, response.read()


def api(opener, method, path, body=None, token=None, expected=200):
    status, data = request(opener, method, path, body, token)
    if status != expected:
        raise AssertionError(f"Synthetic API {method} returned {status}, expected {expected}")
    return json.loads(data) if data else None


def email(subject, body):
    return (
        f"From: recovered@example.test\r\nTo: final@example.test\r\nSubject: {subject}\r\n"
        "Content-Type: text/plain; charset=utf-8\r\n\r\n"
    ).encode() + body + b"\r\n"


def too_many_parts():
    headers = (
        "From: rejected@example.test\r\nTo: old@example.test\r\nSubject: rejected MIME\r\n"
        "MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=synthetic\r\n\r\n"
    )
    part = "--synthetic\r\nContent-Type: text/plain\r\n\r\nrejected body\r\n"
    return (headers + part * 1001 + "--synthetic--\r\n").encode()


def envelope(smtp, sender, recipient, body, expected):
    if smtp.mail(sender)[0] != 250 or smtp.rcpt(recipient)[0] != 250:
        raise AssertionError("SMTP rejected a synthetic envelope")
    code, _ = smtp.data(body)
    if code != expected:
        raise AssertionError(f"SMTP DATA returned {code}, expected {expected}")


def expect_cleared(smtp):
    if smtp.rcpt("stale-probe@example.test")[0] != 503 or smtp.docmd("DATA")[0] != 503:
        raise AssertionError("SMTP retained a previous envelope after rejection")


with sqlite3.connect(DATABASE, timeout=10) as db:
    if db.execute("SELECT COUNT(*) FROM mailbox").fetchone()[0] != 0:
        raise SystemExit("Refusing to use a non-empty fixture database")

admin = client()
token = None
if MODE == "auth":
    password = os.environ["MP_LOCAL_ADMIN_PASSWORD"]
    login = urllib.parse.urlencode({"username": "admin", "password": password}).encode()
    status, _ = request(admin, "POST", "/auth/login", login, content_type="application/x-www-form-urlencoded")
    if status != 303:
        raise AssertionError("Synthetic administrator sign-in failed")
    group = api(admin, "POST", "/api/v1/groups", {"name": "SMTP recovery fixture"}, expected=201)["id"]
    projects = [
        api(admin, "POST", f"/api/v1/groups/{group}/projects", {"name": name}, expected=201)["id"]
        for name in ("SMTP visible", "SMTP other")
    ]
    envs = [api(admin, "GET", f"/api/v1/projects/{project}/environments")["environments"][0]["id"] for project in projects]
    base = f"/api/v1/environments/{envs[0]}"
    other_base = f"/api/v1/environments/{envs[1]}"
    token = api(admin, "POST", base + "/tokens", {"name": "SMTP recovery", "role": "developer", "ttl_seconds": 3600}, expected=201)
elif MODE == "open":
    base = "/api/v1/environments/__messagepit_legacy_environment__"
else:
    base = "/api/v1"

with smtplib.SMTP("127.0.0.1", 1025, timeout=30) as smtp:
    smtp.ehlo()
    if token:
        smtp.login("mpt_" + token["token"]["id"], token["secret"])
    envelope(smtp, "rejected@example.test", "old@example.test", too_many_parts(), 554)
    expect_cleared(smtp)
    envelope(smtp, "recovered@example.test", "final@example.test", email("recovered MIME", b"accepted MIME body"), 250)
    if MODE != "standalone":
        oversized = email("rejected size", b"x" * ((10 << 20) + 64))
        envelope(smtp, "rejected@example.test", "old@example.test", oversized, 552)
        expect_cleared(smtp)
        envelope(smtp, "recovered@example.test", "final@example.test", email("recovered size", b"accepted size body"), 250)

expected_subjects = {"recovered MIME"} if MODE == "standalone" else {"recovered MIME", "recovered size"}
with sqlite3.connect(DATABASE, timeout=10) as db:
    subjects = [row[0] for row in db.execute("SELECT Subject FROM mailbox")]
    if len(subjects) != len(expected_subjects) or set(subjects) != expected_subjects:
        raise AssertionError("Rejected or unexpected messages reached the fixture mailbox")
    if MODE == "auth":
        owners = db.execute("SELECT DISTINCT EnvironmentID FROM message_ownership WHERE Kind = 'email'").fetchall()
        if owners != [(envs[0],)]:
            raise AssertionError("SMTP recovery crossed the scoped environment")

reader = client()
secret = token["secret"] if token else None
records = api(reader, "GET", base + "/messages", token=secret)["messages"]
if len(records) != len(expected_subjects) or {record["Subject"] for record in records} != expected_subjects:
    raise AssertionError("The API returned the wrong recovered messages")
if MODE == "auth":
    status, data = request(reader, "GET", other_base + "/messages", token=secret)
    if status != 404 or b"recovered MIME" in data:
        raise AssertionError("The SMTP credential accessed another project's data")
for record in records:
    raw_path = (
        f"/api/v1/message/{record['ID']}/raw?dl=1"
        if MODE == "standalone"
        else f"{base}/messages/{record['ID']}/raw?dl=1"
    )
    status, raw = request(reader, "GET", raw_path, token=secret)
    if status != 200 or b"recovered@example.test" not in raw or b"final@example.test" not in raw:
        raise AssertionError("A recovered message lost its envelope")
    if any(marker in raw for marker in (b"rejected@example.test", b"old@example.test", b"stale-probe@example.test", b"rejected body")):
        raise AssertionError("A recovered message retained rejected data")

print(f"PASS: {MODE} SMTP MIME rejection, same-connection recovery, API reads" +
      (", size rejection" if MODE != "standalone" else "") +
      (", cross-project denial" if MODE == "auth" else ""))
