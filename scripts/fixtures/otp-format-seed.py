#!/usr/bin/env python3
"""Seed verification-code examples in a disposable loopback workspace."""

import argparse
from email.message import EmailMessage
import smtplib
from urllib.parse import urlencode
from urllib.request import Request, urlopen

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--smtp-port", type=int, required=True)
parser.add_argument("--twilio-port", type=int, required=True)
args = parser.parse_args()
for port in (args.smtp_port, args.twilio_port):
    if not 1 <= port <= 65535:
        parser.error("ports must be between 1 and 65535")

messages = (
    "OTP: 1234-5678",
    "OTP: ABC-1234",
    "OTP: १२३४५६",
    "رمز التحقق: ١٢٣٤\u200f٥٦٧٨",
    "OTP: 004201 expires in 5 minutes",
)
for body in messages:
    data = urlencode({"From": "+15550001111", "To": "+15552223333", "Body": body}).encode()
    url = f"http://127.0.0.1:{args.twilio_port}/2010-04-01/Accounts/ACsynthetic/Messages.json"
    with urlopen(Request(url, data=data, method="POST"), timeout=10) as response:
        if response.status != 201:
            raise RuntimeError(f"Synthetic SMS capture returned {response.status}")

message = EmailMessage()
message["From"] = "sender@example.test"
message["To"] = "recipient@example.test"
message["Subject"] = "Synthetic verification format email"
message.set_content("Your verification code: 004-201")
with smtplib.SMTP("127.0.0.1", args.smtp_port, timeout=10) as smtp:
    smtp.send_message(message)
print("Seeded synthetic verification-format email and SMS captures.")
