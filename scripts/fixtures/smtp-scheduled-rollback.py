#!/usr/bin/env python3
"""Check queued SMTP work across a disposable old/new application restart."""
import base64
import datetime
import email.utils
import json
import os
import smtplib
import sqlite3
import sys
import time
import urllib.request

if (os.environ.get("MIM_DEVLAB_SMTP_ROLLBACK_FIXTURE") != "1"
        or os.environ.get("MP_DATABASE") != "/state/devlab.db"
        or len(sys.argv) != 2 or sys.argv[1] not in ("enqueue", "legacy", "resume")):
    raise SystemExit("Refusing to run outside the disposable rollback fixture")
phase = sys.argv[1]
smtp_api = os.environ.get("MIM_DEVLAB_SMTP_API_FIXTURE") == "1"
substitutions = os.environ.get("MIM_DEVLAB_SMTP_SUBSTITUTIONS_FIXTURE") == "1"
recipient_variables = os.environ.get("MIM_DEVLAB_SMTP_RECIPIENT_VARIABLES_FIXTURE") == "1"
variable_container = os.environ.get("MIM_DEVLAB_SMTP_VARIABLE_CONTAINER_FIXTURE") == "1"
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def get(path):
    with opener.open("http://127.0.0.1:8025" + path, timeout=5) as response:
        return json.load(response)


for attempt in range(100):
    try:
        with opener.open("http://127.0.0.1:8025/readyz", timeout=2) as response:
            if response.status == 200:
                break
    except OSError:
        pass
    if attempt == 99:
        raise AssertionError("Rollback fixture did not become ready")
    time.sleep(.25)

if substitutions or recipient_variables:
    if phase == "enqueue":
        if get("/api/v1/messages")["messages"] or get("/api/v1/scheduled-emails")["scheduled"]:
            raise AssertionError("Rollback fixture is not empty")
        due = int(time.time()) + 3600
        if recipient_variables:
            header = json.dumps({"alice@example.test": {"name": "Alice"}, "badr@example.test": {"name": "Badr"}})
            scheduled = email.utils.format_datetime(datetime.datetime.fromtimestamp(due, datetime.timezone.utc))
            raw = ("From: sender@example.test\r\nTo: %recipient%\r\nSubject: Welcome %recipient.name%\r\n"
                   "Message-ID: <recipient-variable-rollback@example.test>\r\n"
                   f"X-Mailgun-Recipient-Variables: {header}\r\nX-Mailgun-Deliver-By: {scheduled}\r\n"
                   "X-Mailgun-Variables: {\"flow\":\"%recipient.name%\"}\r\n"
                   "Content-Type: text/plain; charset=utf-8\r\n\r\nHello %recipient.name%\r\n").encode()
            if variable_container:
                encoded = base64.b64encode(header.encode())
                raw = (b"From: wrapper@example.test\r\nContent-Type: multipart/mailgun-variables; boundary=wrapper\r\n\r\n"
                       b"--wrapper\r\nContent-Type: application/json\r\nContent-Transfer-Encoding: base64\r\n\r\n" + encoded +
                       b"\r\n--wrapper\r\nContent-Type: message/rfc822\r\n\r\n" + raw + b"\r\n--wrapper--\r\n")
            envelope = ["alice@example.test", "badr@example.test"]
        else:
            header = json.dumps({"to": ["alice@example.test", "badr@example.test"], "sub": {"-name-": ["Alice", "Badr"]},
                                 "send_each_at": [due, due], "unique_args": {"flow": "-name-"}})
            raw = ("From: sender@example.test\r\nTo: placeholder@example.test\r\nSubject: Welcome -name-\r\n"
                   "Message-ID: <substitution-rollback@example.test>\r\n"
                   f"X-SMTPAPI: {header}\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nHello -name-\r\n").encode()
            envelope = ["placeholder@example.test"]
        with smtplib.SMTP("127.0.0.1", 1025, timeout=10) as smtp:
            if smtp.sendmail("sender@example.test", envelope, raw):
                raise AssertionError("Personalized rollback message was not accepted")
        pending = get("/api/v1/scheduled-emails")["scheduled"]
        if len(pending) != 1 or pending[0]["count"] != 2 or get("/api/v1/messages")["messages"]:
            raise AssertionError("Personalized rollback batch was not queued")
    elif phase == "legacy":
        with sqlite3.connect("/state/devlab.db", timeout=10) as db:
            rows = db.execute("SELECT ID, Payload FROM scheduled_emails").fetchall()
            if len(rows) != 1:
                raise AssertionError("Expected one personalized rollback batch")
            item_id, encoded = rows[0]
            payload = json.loads(encoded)
            past = int((time.time() - 1) * 1000)
            for item in payload["smtp_timed"]["items"]:
                item["due"] = past
            updated = json.dumps(payload, separators=(",", ":"))
            db.execute("UPDATE scheduled_emails SET Payload = ?, Size = ?, Due = ?, RetryAfter = 0 WHERE ID = ?",
                       (updated, len(updated.encode()), past, item_id))
        deadline = time.monotonic() + 15
        while True:
            pending = get("/api/v1/scheduled-emails")["scheduled"]
            messages = get("/api/v1/messages")["messages"]
            if not pending and len(messages) == 2:
                break
            if time.monotonic() > deadline:
                raise AssertionError("Previous worker did not release the personalized batch")
            time.sleep(.25)
        for item in messages:
            detail = get("/api/v1/message/" + item["ID"])
            expected = "Alice" if detail["To"][0]["Address"] == "alice@example.test" else "Badr"
            if detail["Subject"] != "Welcome " + expected or "Hello " + expected not in detail["Text"]:
                raise AssertionError("Previous worker lost personalized content")
            if detail.get("CaptureMetadata") != {"flow": expected} or detail.get("CaptureMetadataUnavailable"):
                raise AssertionError("Previous worker lost personalized event metadata")
    else:
        time.sleep(2)
        pending = get("/api/v1/scheduled-emails")["scheduled"]
        messages = get("/api/v1/messages")["messages"]
        if pending or {item["Subject"] for item in messages} != {"Welcome Alice", "Welcome Badr"} or len(messages) != 2:
            raise AssertionError("Resuming the current worker duplicated or lost personalized captures")
    print(json.dumps({"result": "PASS", "phase": phase, "check": "personalized rollback"}))
    sys.exit(0)

if phase == "enqueue":
    if get("/api/v1/messages")["messages"] or get("/api/v1/scheduled-emails")["scheduled"]:
        raise AssertionError("Rollback fixture is not empty")
    due = email.utils.format_datetime(datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(hours=1))
    if smtp_api:
        timestamp = int(time.time()) + 3600
        options = json.dumps({"to": ["one@example.test", "two@example.test"], "send_each_at": [timestamp, timestamp]})
        scheduling = f"X-SMTPAPI: {options}\r\n"
    else:
        scheduling = f"X-Mailgun-Deliver-By: {due}\r\n"
    raw = ("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Protected SMTP\r\n"
           "Message-ID: <rollback-protected@example.test>\r\n"
           f"{scheduling}\r\nSynthetic body\r\n").encode()
    with smtplib.SMTP("127.0.0.1", 1025, timeout=10) as smtp:
        for _ in range(2):
            if smtp.sendmail("sender@example.test", ["recipient@example.test"], raw):
                raise AssertionError("Protected SMTP message was not accepted")
    fields = [("from", "sender@example.test"), ("to", "recipient@example.test"), ("subject", "Ordinary queued email"),
              ("text", "Synthetic body"), ("o:deliverytime", due)]
    boundary = "SyntheticRollbackMultipartBoundary"
    body = ("".join(f'--{boundary}\r\nContent-Disposition: form-data; name="{key}"\r\n\r\n{value}\r\n' for key, value in fields)
            + f"--{boundary}--\r\n").encode()
    req = urllib.request.Request("http://127.0.0.1:8100/v3/example.test/messages", data=body,
                                 headers={"Content-Type": f"multipart/form-data; boundary={boundary}"}, method="POST")
    with opener.open(req, timeout=10) as response:
        if response.status != 200:
            raise AssertionError("Ordinary queued email was not accepted")
    if len(get("/api/v1/scheduled-emails")["scheduled"]) != 3:
        raise AssertionError("Expected three queued rollback fixtures")
elif phase == "legacy":
    with sqlite3.connect("/state/devlab.db", timeout=10) as db:
        db.execute("UPDATE scheduled_emails SET Due = ?", (int((time.time() - 1) * 1000),))
    deadline = time.monotonic() + 12
    while True:
        pending = get("/api/v1/scheduled-emails")["scheduled"]
        messages = get("/api/v1/messages")["messages"]
        if len(pending) == 2 and all(item["attempts"] > 0 for item in pending) and len(messages) == 1:
            break
        if time.monotonic() > deadline:
            raise AssertionError("Previous worker did not retain protected jobs and capture the ordinary control")
        time.sleep(.25)
    if messages[0]["Subject"] != "Ordinary queued email":
        raise AssertionError("Previous worker captured a duplicate-sensitive message")
else:
    with sqlite3.connect("/state/devlab.db", timeout=10) as db:
        if smtp_api:
            for item_id, encoded in db.execute("SELECT ID, Payload FROM scheduled_emails").fetchall():
                payload = json.loads(encoded)
                for item in payload["smtp_timed"]["items"]:
                    item["due"] = int((time.time() - 1) * 1000)
                updated = json.dumps(payload, separators=(",", ":"))
                db.execute("UPDATE scheduled_emails SET Payload = ?, Size = ? WHERE ID = ?", (updated, len(updated.encode()), item_id))
        db.execute("UPDATE scheduled_emails SET RetryAfter = 0")
    deadline = time.monotonic() + 12
    while True:
        pending = get("/api/v1/scheduled-emails")["scheduled"]
        messages = get("/api/v1/messages")["messages"]
        if not pending and len(messages) == (3 if smtp_api else 2):
            break
        if time.monotonic() > deadline:
            raise AssertionError("Current worker did not recover the queued jobs")
        time.sleep(.25)
    if {item["Subject"] for item in messages} != {"Ordinary queued email", "Protected SMTP"}:
        raise AssertionError("Recovery lost a capture or failed duplicate suppression")
    if smtp_api:
        targets = {item["To"][0]["Address"] for item in messages if item["Subject"] == "Protected SMTP"}
        if targets != {"one@example.test", "two@example.test"}:
            raise AssertionError("Recovery did not retain exactly one capture for each recipient")
print(json.dumps({"result": "PASS", "phase": phase}))
