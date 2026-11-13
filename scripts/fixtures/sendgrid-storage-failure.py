"""Run inside the disposable standalone container with an empty /state/devlab.db."""

import json
import os
from pathlib import Path
import sqlite3
from urllib.error import HTTPError
from urllib.request import ProxyHandler, Request, build_opener


if os.environ.get("DEVLAB_SYNTHETIC_STORAGE_TEST") != "1":
    raise SystemExit("Run only in the explicitly enabled disposable test container.")
database = Path("/state/devlab.db")
if not database.is_file():
    raise SystemExit("The isolated standalone database is missing.")

opener = build_opener(ProxyHandler({}))


def send(recipients):
    payload = {
        "from": {"email": "sender@example.test"},
        "subject": "Synthetic storage failure",
        "personalizations": [{"to": [{"email": recipient} for recipient in recipients]}],
        "content": [{"type": "text/plain", "value": "Synthetic test"}],
    }
    request = Request(
        "http://127.0.0.1:8100/v3/mail/send",
        data=json.dumps(payload).encode(),
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    try:
        with opener.open(request, timeout=10) as response:
            return response.status, response.read()
    except HTTPError as error:
        return error.code, error.read()


with sqlite3.connect(database, timeout=10) as db:
    if db.execute("SELECT COUNT(*) FROM mailbox").fetchone()[0] != 0:
        raise SystemExit("The isolated database must start empty.")
    db.execute(
        "CREATE TRIGGER reject_capture BEFORE INSERT ON mailbox "
        "WHEN instr(NEW.Metadata, 'two@example.test') > 0 "
        "BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END"
    )
    db.commit()
    try:
        status, body = send(["one@example.test", "two@example.test", "three@example.test"])
        assert status == 500, f"Expected HTTP 500, got {status}"
        assert "errors" in json.loads(body), "Expected a JSON error response"
        assert b"synthetic failure" not in body and b"example.test" not in body, "Response leaked details"
        records = db.execute("SELECT Metadata FROM mailbox").fetchall()
        assert len(records) == 1 and "one@example.test" in records[0][0], "Unexpected partial batch"
    finally:
        db.execute("DROP TRIGGER reject_capture")
        db.commit()
    status, _ = send(["retry@example.test"])
    assert status == 202, f"Recovery returned HTTP {status}"
    assert db.execute("SELECT COUNT(*) FROM mailbox").fetchone()[0] == 2, "Recovery capture is missing"

print("PASS: standalone SendGrid storage failure, partial-batch stop and recovery over HTTP")
