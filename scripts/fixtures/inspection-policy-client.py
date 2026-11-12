#!/usr/bin/env python3
"""Synthetic management, SMTP and link-check client for the isolated drill."""
import http.cookiejar
import json
import smtplib
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from email.message import EmailMessage

origin = "http://127.0.0.1:8025"
settings = json.load(sys.stdin)


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


client = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()), NoRedirect())


def request(method, path, data=None, form=False, expected=200):
    headers = {"Origin": origin}
    body = None
    if data is not None:
        body = urllib.parse.urlencode(data).encode() if form else json.dumps(data).encode()
        headers["Content-Type"] = "application/x-www-form-urlencoded" if form else "application/json"
    req = urllib.request.Request(origin + path, data=body, headers=headers, method=method)
    try:
        response = client.open(req, timeout=10)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        status, result = response.status, response.read()
    if status != expected:
        raise RuntimeError(f"{path}: HTTP {status}, expected {expected}")
    return json.loads(result) if result and 200 <= status < 300 else None


for _ in range(100):
    try:
        request("GET", "/readyz")
        break
    except (OSError, urllib.error.URLError):
        time.sleep(0.2)
else:
    raise RuntimeError("isolated application readiness timed out")

request("POST", "/auth/login", {"username": "admin", "password": settings["password"], "return_to": "/groups"}, form=True, expected=303)
group = request("POST", "/api/v1/groups", {"name": "Inspection policy"}, expected=201)["id"]
project = request("POST", f"/api/v1/groups/{group}/projects", {"name": "Synthetic project"}, expected=201)["id"]
environment = request("GET", f"/api/v1/projects/{project}/environments")["environments"][0]["id"]
base = f"/api/v1/environments/{environment}"
issued = request("POST", base + "/tokens", {"name": "Synthetic client", "role": "developer", "ttl_seconds": 3600}, expected=201)

blocked = [
    "http://0.0.0.1:65534/", "http://100.64.0.1:65534/", "http://192.0.0.8:65534/",
    "http://192.0.2.1:65534/", "http://198.18.0.1:65534/", "http://[::8.8.8.8]:65534/",
    "http://[64:ff9b::6440:101]:65534/", "http://[64:ff9b:1::1]:65534/",
    "http://[2001:db8::1]:65534/", "http://[2002:a00:1::1]:65534/", "http://[fec0::1]:65534/",
]
public = [
    "http://1.1.1.1:65534/", "http://192.0.0.9:65534/", "http://[2001:1::1]:65534/",
    "http://[2002:808:808::1]:65534/", "http://[64:ff9b::c000:9]:65534/",
]
message = EmailMessage()
message["From"], message["To"], message["Subject"] = "sender@example.test", "recipient@example.test", "Synthetic inspection"
message.set_content("Synthetic link checks")
message.add_alternative("<html><body>" + "".join(f'<a href="{url}">test</a>' for url in blocked + public) + "</body></html>", subtype="html")
with smtplib.SMTP("127.0.0.1", 1025, timeout=10) as smtp:
    smtp.login("mpt_" + issued["token"]["id"], issued["secret"])
    smtp.send_message(message)
records = request("GET", base + "/messages")["messages"]
if len(records) != 1:
    raise RuntimeError("synthetic email was not captured")
message_id = records[0]["ID"]
result = request("GET", f"/api/v1/message/{message_id}/link-check?follow=1")
statuses = {link["URL"]: link["StatusCode"] for link in result["Links"]}
if set(statuses) != set(blocked + public) or any(statuses[url] != 451 for url in blocked) or any(statuses[url] != 0 for url in public):
    raise RuntimeError("unexpected synthetic link statuses: " + json.dumps(statuses, sort_keys=True))
request("DELETE", base + "/messages/" + message_id, expected=204)
request("DELETE", base + "/tokens/" + issued["token"]["id"], expected=204)
if request("GET", base + "/messages")["messages"]:
    raise RuntimeError("synthetic capture remains")
print("PASS: scoped SMTP capture, blocked link inspection, public-address policy distinction and cleanup")
