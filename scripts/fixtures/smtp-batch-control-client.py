#!/usr/bin/env python3
"""Exercise batch controls using real SMTP against a disposable local instance."""

import http.client
import json
import smtplib
import ssl
import sys
import time
import urllib.parse


MODES = {"standalone", "open", "local", "rqlite", "implicit_tls"}
MODE = sys.argv[1] if len(sys.argv) == 2 else ""
if MODE not in MODES:
    raise SystemExit("A disposable standalone, open, local, rqlite or implicit_tls mode is required")

ORIGIN = "http://127.0.0.1:8025"
LEGACY_ENVIRONMENT = "__messagepit_legacy_environment__"


def request(port, method, path, expected, payload=None, headers=None):
    """Use only loopback and show no response body or credentials on error."""
    request_headers = dict(headers or {})
    body = None
    if payload is not None:
        body = json.dumps(payload, separators=(",", ":")).encode()
        request_headers["Content-Type"] = "application/json"
    connection = http.client.HTTPConnection("127.0.0.1", port, timeout=6)
    try:
        connection.request(method, path, body=body, headers=request_headers)
        response = connection.getresponse()
        data = response.read()
        if response.status != expected:
            raise AssertionError(f"{method} {path} returned {response.status}; expected {expected}")
        return response.status, dict(response.getheaders()), json.loads(data) if data and response.status < 300 else None
    finally:
        connection.close()


def wait_ready():
    for attempt in range(100):
        try:
            request(8025, "GET", "/readyz", 200)
            return
        except (OSError, AssertionError, http.client.HTTPException):
            if attempt == 99:
                raise AssertionError("Disposable application did not become ready") from None
            time.sleep(0.5)


def expect_smtp_rejection(client, message):
    try:
        client.sendmail("sender@example.test", ["placeholder@example.test"], message)
    except smtplib.SMTPResponseException as exc:
        if 400 <= exc.smtp_code < 600:
            return
        raise AssertionError("Rejected SMTP request returned an unexpected code") from None
    raise AssertionError("SMTP accepted a request that should have been rejected")


def message(subject, header, serial):
    encoded = json.dumps(header, separators=(",", ":"))
    return (
        "From: sender@example.test\r\n"
        "To: placeholder@example.test\r\n"
        f"Subject: {subject}\r\n"
        f"Message-ID: <smtp-batch-{MODE}-{serial}@example.test>\r\n"
        f"X-SMTPAPI: {encoded}\r\n"
        "\r\nSynthetic SMTP batch message\r\n"
    )


def main():
    wait_ready()
    cookie = ""
    if MODE == "local":
        conn = http.client.HTTPConnection("127.0.0.1", 8025, timeout=6)
        body = urllib.parse.urlencode({"username": "admin", "password": "synthetic-email-admin-password"})
        try:
            conn.request("POST", "/auth/login", body, {"Origin": ORIGIN, "Content-Type": "application/x-www-form-urlencoded"})
            response = conn.getresponse()
            response.read()
            if response.status != 303:
                raise AssertionError("Synthetic administrator login failed")
            cookie = (response.getheader("Set-Cookie") or "").split(";", 1)[0]
            if not cookie.startswith("messagepit_session="):
                raise AssertionError("Synthetic administrator session missing")
        finally:
            conn.close()

    management_headers = {"Origin": ORIGIN}
    if cookie:
        management_headers["Cookie"] = cookie

    def api(method, path, expected=200, payload=None):
        return request(8025, method, path, expected, payload, management_headers)[2]

    environment = ""
    other_environment = ""
    writer = viewer = other_writer = None
    if MODE == "open":
        # SMTP deliberately selects the configured default environment in open mode.
        environment = LEGACY_ENVIRONMENT
        group = api("POST", "/api/v1/groups", 201, {"name": "Synthetic SMTP batch isolation"})
        project = api("POST", f"/api/v1/groups/{group['id']}/projects", 201, {"name": "Other"})
        other_environment = api("GET", f"/api/v1/projects/{project['id']}/environments")["environments"][0]["id"]
    elif MODE == "local":
        group = api("POST", "/api/v1/groups", 201, {"name": "Synthetic SMTP batch"})
        environments = []
        for name in ("Allowed", "Other"):
            project = api("POST", f"/api/v1/groups/{group['id']}/projects", 201, {"name": name})
            environments.append(api("GET", f"/api/v1/projects/{project['id']}/environments")["environments"][0]["id"])
        environment, other_environment = environments

        def issue(target, role):
            return api(
                "POST",
                f"/api/v1/environments/{target}/tokens",
                201,
                {"name": "SMTP batch fixture", "role": role, "ttl_seconds": 3600},
            )

        writer, viewer = issue(environment, "developer"), issue(environment, "viewer")
        other_writer = issue(other_environment, "developer")

    compatible_headers = {}
    if MODE == "open":
        compatible_headers["X-DevLab-Environment"] = environment
    elif writer:
        compatible_headers["Authorization"] = "Bearer " + writer["secret"]

    def compatible(method, path, expected, payload=None, headers=None):
        return request(8100, method, path, expected, payload, compatible_headers if headers is None else headers)[2]

    batch = compatible("POST", "/v3/mail/batch", 201)["batch_id"]
    if not isinstance(batch, str) or not batch:
        raise AssertionError("Batch creation did not return an ID")
    other_batch = ""
    if MODE == "open":
        other_batch = compatible("POST", "/v3/mail/batch", 201, headers={"X-DevLab-Environment": other_environment})["batch_id"]
    base = "/api/v1" if MODE in {"standalone", "rqlite", "implicit_tls"} else f"/api/v1/environments/{environment}"

    def queue():
        return api("GET", base + "/scheduled-emails")["scheduled"]

    def captures():
        return api("GET", base + "/messages")["messages"]

    def client(secret=None, tls=False):
        context = ssl.create_default_context(cafile="/tmp/smtp-cert.pem")
        if MODE == "implicit_tls":
            smtp = smtplib.SMTP_SSL("127.0.0.1", 1025, timeout=8, context=context)
        else:
            smtp = smtplib.SMTP("127.0.0.1", 1025, timeout=8)
        try:
            smtp.ehlo()
            if tls and MODE != "implicit_tls":
                smtp.starttls(context=context)
                smtp.ehlo()
            if secret:
                smtp.login(secret, secret)
        except Exception:
            smtp.close()
            raise
        return smtp

    now = int(time.time())
    with client(writer["secret"] if writer else None) as smtp:
        smtp.sendmail("sender@example.test", ["placeholder@example.test"], message("Global scheduled", {"batch_id": batch, "send_at": now + 1200}, 1))
        with client(writer["secret"] if writer else None, tls=True) as secure_smtp:
            secure_smtp.sendmail(
                "sender@example.test",
                ["placeholder@example.test"],
                message(
                    "Personalized schedule",
                    {
                        "batch_id": batch,
                        "to": ["immediate@example.test", "future-a@example.test", "future-b@example.test"],
                        "send_each_at": [now - 60, now + 1800, now + 2400],
                    },
                    2,
                ),
            )
        pending = queue()
        if not pending or sum(item["count"] for item in pending) != 3 or any(item.get("batch_id") != batch for item in pending):
            raise AssertionError("SMTP scheduled work was not grouped in the shared queue")
        if len(captures()) != 1:
            raise AssertionError("Mixed SMTP schedule did not capture exactly its immediate recipient")
        compatible("POST", "/v3/user/scheduled_sends", 201, {"batch_id": batch, "status": "pause"})
        if any(item.get("batch_status") != "pause" for item in queue()):
            raise AssertionError("Pause was not visible on every SMTP queue entry")
        expect_smtp_rejection(smtp, message("Paused immediate", {"batch_id": batch}, 3))
        if len(captures()) != 1 or sum(item["count"] for item in queue()) != 3:
            raise AssertionError("A rejected paused SMTP submission changed stored work")
        compatible("PATCH", f"/v3/user/scheduled_sends/{batch}", 204, {"status": "cancel"})
        if any(item.get("batch_status") != "cancel" for item in queue()):
            raise AssertionError("Cancellation was not visible on every SMTP queue entry")
        compatible("DELETE", f"/v3/user/scheduled_sends/{batch}", 204)
        if any(item.get("batch_status") for item in queue()):
            raise AssertionError("Resume did not clear the SMTP batch control")
        smtp.sendmail("sender@example.test", ["placeholder@example.test"], message("Active immediate", {"batch_id": batch}, 4))
        if len(captures()) != 2:
            raise AssertionError("An active immediate SMTP submission was not captured")
        expect_smtp_rejection(smtp, message("Unknown batch", {"batch_id": "unknown-synthetic", "send_at": now + 3000}, 5))
        if len(captures()) != 2 or sum(item["count"] for item in queue()) != 3:
            raise AssertionError("Unknown batch altered stored work")

        if MODE == "open":
            expect_smtp_rejection(smtp, message("Wrong environment", {"batch_id": other_batch, "send_at": now + 3000}, 6))
            if len(captures()) != 2 or sum(item["count"] for item in queue()) != 3:
                raise AssertionError("Another environment's batch altered default SMTP work")
        if MODE == "local":
            try:
                with client(viewer["secret"]):
                    raise AssertionError("Viewer credential authenticated for SMTP capture")
            except smtplib.SMTPAuthenticationError:
                pass
            with client(other_writer["secret"]) as other_smtp:
                expect_smtp_rejection(other_smtp, message("Wrong environment", {"batch_id": batch, "send_at": now + 3000}, 6))
            api("DELETE", base + "/tokens/" + writer["token"]["id"], 204)
            expect_smtp_rejection(smtp, message("Revoked writer", {"batch_id": batch, "send_at": now + 3000}, 7))

    for item in queue():
        api("DELETE", base + "/scheduled-emails/" + item["id"], 204)
    if queue():
        raise AssertionError("Scheduled fixture work remained after cleanup")
    print(json.dumps({"result": "PASS", "mode": MODE, "client": "Python smtplib", "checks": ["verified implicit TLS" if MODE == "implicit_tls" else "SMTP and verified STARTTLS", "global and recipient schedules", "mixed immediate", "pause", "cancel", "resume", "unknown batch", "cross-environment denial" if MODE in {"open", "local"} else "cleanup", "revocation" if MODE == "local" else "cleanup"]}))


if __name__ == "__main__":
    try:
        main()
    except (AssertionError, OSError, smtplib.SMTPException, http.client.HTTPException, KeyError, ValueError) as exc:
        raise SystemExit(str(exc)) from None
