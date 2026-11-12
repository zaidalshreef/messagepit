#!/usr/bin/env python3
"""Create synthetic local accounts and CID messages in an isolated test instance."""

import argparse
import base64
from email.message import EmailMessage
import http.cookiejar
import json
import smtplib
import urllib.parse
import urllib.request


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--http-port", type=int, required=True)
    parser.add_argument("--smtp-port", type=int, required=True)
    args = parser.parse_args()
    if not all(1 <= value <= 65535 for value in (args.http_port, args.smtp_port)):
        parser.error("ports must be between 1 and 65535")
    origin = f"http://127.0.0.1:{args.http_port}"
    opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))

    def call(method, path, payload=None):
        data = json.dumps(payload).encode() if payload is not None else None
        headers = {"Origin": origin}
        if data is not None:
            headers["Content-Type"] = "application/json"
        request = urllib.request.Request(origin + path, data=data, headers=headers, method=method)
        with opener.open(request, timeout=10) as response:
            body = response.read()
        return json.loads(body) if body else None

    form = urllib.parse.urlencode({"username": "admin", "password": "synthetic-cid-admin-password"}).encode()
    request = urllib.request.Request(origin + "/auth/login", data=form, headers={"Origin": origin}, method="POST")
    with opener.open(request, timeout=10) as response:
        response.read()
    call("POST", "/api/v1/local-users", {"username": "cid-viewer", "password": "synthetic-cid-viewer-password"})
    group = call("POST", "/api/v1/groups", {"name": "CID test group"})
    call("POST", f"/api/v1/groups/{group['id']}/members", {"subject": "cid-viewer"})
    gif = base64.b64decode("R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==")

    for project_name, subject in (("CID visible project", "Authorized CID capture"), ("CID hidden project", "Hidden CID capture")):
        project = call("POST", f"/api/v1/groups/{group['id']}/projects", {"name": project_name})
        if project_name == "CID visible project":
            call("POST", f"/api/v1/projects/{project['id']}/members", {"subject": "cid-viewer", "role": "viewer"})
        environments = call("GET", f"/api/v1/projects/{project['id']}/environments")["environments"]
        environment = environments[0]["id"]
        issued = call("POST", f"/api/v1/environments/{environment}/tokens", {"name": "Synthetic SMTP", "role": "developer", "ttl_seconds": 3600})
        message = EmailMessage()
        message["From"] = "sender@example.test"
        message["To"] = "recipient@example.test"
        message["Subject"] = subject
        message.set_content("Synthetic authenticated CID capture.")
        message.add_alternative('<html><body><img alt="Protected logo" src="cid:logo@example.test"></body></html>', subtype="html")
        message.get_payload()[-1].add_related(
            gif, maintype="image", subtype="gif", cid="<logo@example.test>", filename="logo.gif", disposition="inline",
        )
        with smtplib.SMTP("127.0.0.1", args.smtp_port, timeout=15) as smtp:
            smtp.login("mpt_" + issued["token"]["id"], issued["secret"])
            smtp.send_message(message)
    print("Seeded two synthetic projects and local CID captures.")


if __name__ == "__main__":
    main()
