#!/usr/bin/env python3
"""Verify SMTP metadata using only an empty, disposable local workspace."""

import http.cookiejar
import json
import os
import smtplib
import sqlite3
import urllib.error
import urllib.parse
import urllib.request

MODE = os.environ.get("MIM_DEVLAB_SMTP_METADATA_FIXTURE")
DATABASE = "/tmp/devlab.db"
ORIGIN = "http://127.0.0.1:8025"
if MODE not in ("standalone", "open", "local") or os.environ.get("MP_DATABASE") != DATABASE:
    raise SystemExit("Refusing to run outside the disposable SMTP metadata fixture")
if MODE == "open" and os.environ.get("MP_OPEN_WORKSPACE") != "true":
    raise SystemExit("The open-workspace fixture is not configured")
if MODE == "local" and os.environ.get("MP_LOCAL_AUTH") != "true":
    raise SystemExit("The local-account fixture is not configured")
with open("/proc/mounts", encoding="utf-8") as mounts:
    if not any(line.split()[1:3] == ["/tmp", "tmpfs"] for line in mounts):
        raise SystemExit("The fixture database must be on a disposable tmpfs")
with sqlite3.connect(DATABASE, timeout=10) as db:
    if db.execute("SELECT COUNT(*) FROM mailbox").fetchone()[0]:
        raise SystemExit("Refusing to use a nonempty fixture mailbox")


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def client():
    return urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()), NoRedirect())


def request(opener, method, path, body=None, token=None, content_type=None):
    headers = {"Origin": os.environ.get("MP_LOCAL_PUBLIC_URL", ORIGIN) if MODE == "local" else ORIGIN}
    if MODE == "local":
        headers["Host"] = urllib.parse.urlparse(headers["Origin"]).netloc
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


admin = client()
token = None
viewer = None
other = None
if MODE == "local":
    login = urllib.parse.urlencode({"username": "admin", "password": os.environ["MP_LOCAL_ADMIN_PASSWORD"]}).encode()
    status, _ = request(admin, "POST", "/auth/login", login, content_type="application/x-www-form-urlencoded")
    if status != 303:
        raise AssertionError("Synthetic administrator sign-in failed")
    group = api(admin, "POST", "/api/v1/groups", {"name": "SMTP metadata fixture"}, expected=201)["id"]
    projects = [api(admin, "POST", f"/api/v1/groups/{group}/projects", {"name": name}, expected=201)["id"]
                for name in ("SMTP metadata project", "Other project")]
    envs = [api(admin, "GET", f"/api/v1/projects/{project}/environments")["environments"][0]["id"] for project in projects]
    base = f"/api/v1/environments/{envs[0]}"
    other = f"/api/v1/environments/{envs[1]}"
    token = api(admin, "POST", base + "/tokens", {"name": "SMTP metadata", "role": "developer", "ttl_seconds": 3600}, expected=201)
    viewer = api(admin, "POST", base + "/tokens", {"name": "SMTP viewer", "role": "viewer", "ttl_seconds": 3600}, expected=201)
    try:
        with smtplib.SMTP("127.0.0.1", 1025, timeout=15) as smtp:
            smtp.login("mpt_" + viewer["token"]["id"], viewer["secret"])
    except smtplib.SMTPAuthenticationError:
        pass
    else:
        raise AssertionError("Viewer credential authenticated for SMTP writing")
elif MODE == "open":
    base = "/api/v1/environments/__messagepit_legacy_environment__"
else:
    base = "/api/v1"


def email(subject, headers):
    return (f"From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: {subject}\r\n"
            "Content-Type: text/plain; charset=utf-8\r\n" + headers + "\r\nSynthetic body\r\n").encode("utf-8")


valid_headers = ("X-PM-Tag: smtp-browser-tag\r\n"
                 "X-PM-Metadata-Scenario: smtp-browser-metadata\r\n"
                 "X-Mailgun-Variables: {\"campaign\":\"smtp-header-browser\",\r\n \"count\":123}\r\n"
                 "X-Mailgun-Variables: {\"active\":true}\r\n"
                 "X-SMTPAPI: {\"unique_args\":{\"event\":\"smtp-event-browser\"}}\r\n"
                 "X-PM-Metadata-Unsafe: <img src=x onerror=alert(1)>\r\n"
                 "X-PM-Metadata-Arabic: =?UTF-8?B?2YXYsdit2KjYpw==?=\r\n"
                 "X-PM-Metadata-Trace: first\r\nX-PM-Metadata-TRACE: second\r\n"
                 "X-PM-Metadata-Trace1: existing\r\n")
invalid_headers = ("X-PM-Tag: first\r\nX-PM-Tag: second\r\n"
                   "X-PM-Metadata-Valid: omitted-marker\r\nX-SMTPAPI: {\"unique_args\":{\"valid\":\"collision\"}}\r\n")
with smtplib.SMTP("127.0.0.1", 1025, timeout=15) as smtp:
    if token:
        smtp.login("mpt_" + token["token"]["id"], token["secret"])
    for subject, headers in (("Synthetic SMTP metadata", valid_headers), ("Synthetic SMTP unavailable", invalid_headers)):
        if smtp.sendmail("sender@example.test", ["recipient@example.test"], email(subject, headers)):
            raise AssertionError("SMTP did not accept the synthetic recipient")
    if token:
        api(admin, "DELETE", base + "/tokens/" + token["token"]["id"], expected=204)
        try:
            smtp.sendmail("sender@example.test", ["recipient@example.test"], email("Revoked SMTP", valid_headers))
        except smtplib.SMTPException:
            pass
        else:
            raise AssertionError("Revoked credential wrote another SMTP message")

records = api(admin, "GET", base + "/messages")["messages"]
by_subject = {record["Subject"]: record for record in records}
if set(by_subject) != {"Synthetic SMTP metadata", "Synthetic SMTP unavailable"}:
    raise AssertionError("Unexpected messages were captured")
if other and api(admin, "GET", other + "/messages")["messages"]:
    raise AssertionError("SMTP metadata crossed environments")
for subject, record in by_subject.items():
    item = f"/api/v1/message/{record['ID']}" if MODE == "standalone" else f"{base}/messages/{record['ID']}"
    detail = api(admin, "GET", item)
    status, raw = request(admin, "GET", item + "/raw?dl=1")
    if status != 200 or b"X-PM-Metadata-" not in raw or b"X-PM-Tag:" not in raw:
        raise AssertionError("Original application headers were not preserved")
    if subject.endswith("metadata"):
        expected = {"scenario": "smtp-browser-metadata", "campaign": "smtp-header-browser", "count": "123", "active": "true", "event": "smtp-event-browser", "unsafe": "<img src=x onerror=alert(1)>",
                    "arabic": "مرحبا", "trace": "first", "trace1": "existing", "trace2": "second"}
        if detail.get("CaptureMetadata") != expected or detail.get("CaptureMetadataUnavailable"):
            raise AssertionError("SMTP metadata did not reach the shared detail")
        if detail.get("Tags") != ["smtp-browser-tag"] or detail.get("CaptureTagsUnavailable"):
            raise AssertionError("SMTP tag did not reach the shared detail")
    elif (detail.get("CaptureMetadata") or not detail.get("CaptureMetadataUnavailable")
          or detail.get("Tags") or not detail.get("CaptureTagsUnavailable")):
        raise AssertionError("Invalid SMTP metadata or tags were partially displayed")

query = urllib.parse.urlencode({"query": "smtp-event-browser"})
if MODE != "standalone":
    found = api(admin, "GET", base + "/messages?" + query)["messages"]
    if len(found) != 1 or found[0]["Subject"] != "Synthetic SMTP metadata":
        raise AssertionError("SMTP metadata was not searchable")
if viewer:
    reader = client()
    found = api(reader, "GET", base + "/messages?" + query, token=viewer["secret"])["messages"]
    if len(found) != 1 or found[0]["ID"] != by_subject["Synthetic SMTP metadata"]["ID"]:
        raise AssertionError("Authorized viewer could not search event metadata")
    detail = api(reader, "GET", base + "/messages/" + found[0]["ID"], token=viewer["secret"])
    if detail.get("CaptureMetadata", {}).get("event") != "smtp-event-browser":
        raise AssertionError("Authorized viewer could not inspect event metadata")
    status, _ = request(reader, "GET", other + "/messages?" + query, token=viewer["secret"])
    if status != 404:
        raise AssertionError("Viewer searched event metadata in another environment")
    api(admin, "DELETE", base + "/tokens/" + viewer["token"]["id"], expected=204)
    status, _ = request(reader, "GET", base + "/messages?" + query, token=viewer["secret"])
    if status != 401:
        raise AssertionError("Revoked viewer could still search event metadata")
print(f"PASS: {MODE} socket SMTP metadata and tags, search, original headers, invalid fallback" +
      (", viewer and revoked credentials, environment isolation" if MODE == "local" else ""))
