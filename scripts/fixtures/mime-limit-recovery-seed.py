#!/usr/bin/env python3
"""Seed only a fresh disposable open workspace for the MIME recovery browser check."""

import os
import smtplib
import sqlite3

if (
    os.environ.get("MIM_DEVLAB_MIME_FIXTURE") != "1"
    or os.environ.get("MP_OPEN_WORKSPACE") != "true"
    or os.environ.get("MP_DATABASE") != "/state/open.db"
):
    raise SystemExit("This fixture requires an explicitly enabled disposable open workspace at /state/open.db")

with sqlite3.connect("/state/open.db", timeout=10) as db:
    if db.execute("SELECT COUNT(*) FROM mailbox").fetchone()[0] != 0:
        raise SystemExit("Refusing to seed a non-empty database")


def message(subject, parts):
    headers = (
        "From: sender@example.test\r\nTo: receiver@example.test\r\n"
        f"Subject: {subject}\r\nMIME-Version: 1.0\r\n"
        "Content-Type: multipart/mixed; boundary=B\r\n\r\n"
    )
    part = "--B\r\nContent-Type: text/plain\r\n\r\nsynthetic body\r\n"
    return (headers + part * parts + "--B--\r\n").encode()


with smtplib.SMTP("127.0.0.1", 1025, timeout=10) as smtp:
    smtp.sendmail("sender@example.test", ["receiver@example.test"], message("Legacy multipart recovery", 2))
    for index in range(20):
        smtp.sendmail("sender@example.test", ["receiver@example.test"], message(f"Synthetic recent {index}", 1))

# Simulate a message captured before the current parser limit was introduced.
with sqlite3.connect("/state/open.db", timeout=10) as db:
    row = db.execute("SELECT ID FROM mailbox WHERE Subject = ?", ("Legacy multipart recovery",)).fetchone()
    if row is None or db.execute("SELECT COUNT(*) FROM mailbox").fetchone()[0] != 21:
        raise SystemExit("Unexpected synthetic capture state")
    db.execute("UPDATE mailbox_data SET Email = ?, Compressed = 0 WHERE ID = ?", (message("Legacy multipart recovery", 1001), row[0]))
    db.execute("UPDATE mailbox SET Created = Created - 60000 WHERE ID = ?", (row[0],))

print("Seeded a synthetic historical email and 20 newer messages")
