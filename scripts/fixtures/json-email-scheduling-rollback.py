#!/usr/bin/env python3
"""Exercise queued JSON email across disposable old/new application restarts."""
import json
import os
import sqlite3
import sys
import time
import urllib.request

if (os.environ.get("MIM_DEVLAB_JSON_ROLLBACK_FIXTURE") != "1"
        or os.environ.get("MP_DATABASE") != "/state/devlab.db"
        or len(sys.argv) != 2 or sys.argv[1] not in ("enqueue", "legacy", "resume")):
    raise SystemExit("Refusing to run outside the disposable rollback fixture")
phase = sys.argv[1]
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

if phase == "enqueue":
    if get("/api/v1/messages")["messages"] or get("/api/v1/scheduled-emails")["scheduled"]:
        raise AssertionError("Rollback fixture is not empty")
    now = int(time.time())
    body = json.dumps({
        "from": {"email": "sender@example.test"}, "subject": "Synthetic",
        "content": [{"type": "text/plain", "value": "Synthetic body"}],
        "categories": ["rollback-scheduled"], "send_at": now + 3600,
        "personalizations": [
            {"to": [{"email": "one@example.test"}, {"email": "two@example.test"}],
             "bcc": [{"email": "blind@example.test"}], "subject": "Old worker group",
             "custom_args": {"scenario": "rollback"}},
            {"to": [{"email": "immediate@example.test"}], "subject": "Immediate", "send_at": now - 60},
            {"to": [{"email": "later@example.test"}], "subject": "Old worker later", "send_at": now + 7200},
        ],
    }).encode()
    request = urllib.request.Request("http://127.0.0.1:8100/v3/mail/send", data=body,
                                     headers={"Content-Type": "application/json"}, method="POST")
    with opener.open(request, timeout=10) as response:
        if response.status != 202:
            raise AssertionError("Scheduled JSON request was not accepted")
    if len(get("/api/v1/scheduled-emails")["scheduled"]) != 2 or len(get("/api/v1/messages")["messages"]) != 1:
        raise AssertionError("Mixed request did not produce its immediate and queued groups")
else:
    if phase == "legacy":
        with sqlite3.connect("/state/devlab.db", timeout=10) as db:
            db.execute("UPDATE scheduled_emails SET Due = ?", (int((time.time() - 1) * 1000),))
    deadline = time.monotonic() + 12
    while True:
        pending = get("/api/v1/scheduled-emails")["scheduled"]
        messages = get("/api/v1/messages")["messages"]
        if not pending and len(messages) == 4:
            break
        if time.monotonic() > deadline:
            raise AssertionError("Queued JSON groups did not survive the application version transition")
        time.sleep(.25)
    subjects = [message["Subject"] for message in messages]
    if subjects.count("Old worker group") != 2 or set(subjects) != {"Immediate", "Old worker group", "Old worker later"}:
        raise AssertionError("The version transition lost or duplicated a capture")
    for message in messages:
        if message["Subject"] == "Old worker group":
            detail = get("/api/v1/message/" + message["ID"])
            if (detail.get("CaptureMetadata", {}).get("scenario") != "rollback"
                    or "rollback-scheduled" not in detail.get("Tags", [])
                    or not any(item["Address"] == "blind@example.test" for item in detail.get("Bcc", []))):
                raise AssertionError("The version transition lost capture metadata")
print(json.dumps({"result": "PASS", "phase": phase}))
