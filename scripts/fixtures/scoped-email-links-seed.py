#!/usr/bin/env python3
"""Seed synthetic email-address fixtures into a fresh local SMTP instance."""

import argparse
from email.message import EmailMessage
import smtplib


def message(subject):
    result = EmailMessage()
    result["From"] = "sender@example.test"
    result["To"] = "recipient@example.test"
    result["Subject"] = subject
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--smtp-port", type=int, required=True)
    args = parser.parse_args()

    with_addresses = message("Synthetic address inspection")
    with_addresses.set_content("https://example.test/text?token=synthetic\nhttps://مثال.إختبار/تأكيد\n")
    with_addresses.add_alternative(
        '<html><head><link rel="stylesheet" href="https://example.test/style.css"></head>'
        '<body><a href="https://example.test/welcome?token=synthetic">Welcome</a>'
        '<img src="http://127.0.0.1:18997/synthetic-tracker" alt="Synthetic">'
        '<a href="https://example.test/' + 'a' * 180 + '">Long address</a></body></html>',
        subtype="html",
    )
    without_addresses = message("Synthetic message without addresses")
    without_addresses.set_content("No web addresses in this synthetic message.\n")

    with smtplib.SMTP("127.0.0.1", args.smtp_port, timeout=15) as smtp:
        smtp.send_message(with_addresses)
        smtp.send_message(without_addresses)
    print("Seeded two synthetic email messages in the local SMTP instance.")


if __name__ == "__main__":
    main()
