#!/usr/bin/env python3
"""Seed synthetic CID edge cases in an isolated local SMTP instance."""

import argparse
import base64
from email.message import EmailMessage
import smtplib


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--smtp-port", type=int, required=True)
    args = parser.parse_args()
    if not 1 <= args.smtp_port <= 65535:
        parser.error("SMTP port must be between 1 and 65535")
    tracker = "http://127.0.0.1:18999"
    gif = base64.b64decode("R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==")

    message = EmailMessage()
    message["From"] = "sender@example.test"
    message["To"] = "recipient@example.test"
    message["Subject"] = "Synthetic CID edge cases"
    message.set_content("Synthetic CID edge cases.")
    message.add_alternative(
        f"""<html><body><h1>CID edge cases</h1>
        <img alt="Encoded image" src="CiD:encoded%2Fasset%40example.test">
        <img alt="Second reference" src="cid:encoded%2Fasset%40example.test">
        <img alt="Duplicate CID" src="cid:duplicate@example.test">
        <img alt="Spoofed image" src="cid:spoof@example.test" onerror="parent.cidEscaped = true">
        <img alt="Missing CID" src="cid:missing@example.test">
        <img alt="Bad CID" src="cid:bad%ZZ">
        <img alt="Oversized CID" src="cid:oversize@example.test">
        <img alt="Tracking pixel" src="{tracker}/cid-pixel">
        <script>parent.cidEscaped = true; fetch('{tracker}/cid-script')</script>
        </body></html>""",
        subtype="html",
    )
    related = message.get_payload()[-1]
    for content_id, filename, content in (
        ("encoded/asset@example.test", "encoded.gif", gif),
        ("duplicate@example.test", "duplicate-one.gif", gif),
        ("duplicate@example.test", "duplicate-two.gif", gif),
        ("spoof@example.test", "spoof.png", b"<svg onload='parent.cidEscaped=true'></svg>"),
        ("oversize@example.test", "oversize.gif", gif + b"\x00" * (2 * 1024 * 1024)),
        ("unused@example.test", "unused.gif", gif),
    ):
        related.add_related(
            content, maintype="image", subtype="png" if filename.endswith(".png") else "gif",
            cid=f"<{content_id}>", filename=filename, disposition="inline",
        )
    with smtplib.SMTP("127.0.0.1", args.smtp_port, timeout=20) as smtp:
        smtp.send_message(message)
    print("Seeded synthetic CID edge cases in the local SMTP instance.")


if __name__ == "__main__":
    main()
