#!/usr/bin/env python3
"""Seed a fresh, isolated local SMTP instance for scoped-html-preview.browser.js."""

import argparse
import base64
from email.headerregistry import Address
from email.message import EmailMessage
import smtplib


def port_number(value):
    port = int(value)
    if not 1 <= port <= 65535:
        raise argparse.ArgumentTypeError("port must be between 1 and 65535")
    return port


def message(subject):
    result = EmailMessage()
    result["From"] = "sender@example.test"
    result["To"] = "recipient@example.test"
    result["Subject"] = subject
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--smtp-port", type=port_number, required=True)
    parser.add_argument("--tracker-port", type=port_number, default=18999)
    args = parser.parse_args()
    tracker = f"http://127.0.0.1:{args.tracker_port}"

    security = message("Synthetic security preview")
    security.set_content("Synthetic plain-text version.")
    security.add_alternative(
        f"""<!doctype html><html><head>
        <meta http-equiv="refresh" content="0;url={tracker}/refresh">
        <link rel="stylesheet" href="{tracker}/stylesheet">
        <style>@import url('{tracker}/import');
        @font-face {{ font-family: tracker; src: url('{tracker}/font'); }}
        .headline {{ color: rgb(16, 91, 75); }}
        .background {{ background-image: url('{tracker}/background'); }}</style>
        </head><body>
        <h1 class="headline">Visual preview marker</h1>
        <p class="background">Synthetic message</p>
        <img src="{tracker}/image" onerror="parent.previewEscaped = true">
        <picture><source srcset="{tracker}/source"><img src="{tracker}/picture"></picture>
        <iframe src="{tracker}/frame"></iframe><object data="{tracker}/object"></object>
        <a href="{tracker}/link" onclick="parent.previewEscaped = true">Link</a>
        <form action="{tracker}/form"><input><button>Submit</button></form>
        <script>parent.previewEscaped = true; fetch('{tracker}/script')</script>
        </body></html>""",
        subtype="html",
    )

    html_only = message("HTML-only message")
    html_only.set_content(
        '<html><body><h1>HTML-only marker</h1><img alt="Inline sample" '
        'src="data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw=="></body></html>',
        subtype="html",
    )

    plain = message("Plain text fixture")
    plain.set_content("Only plain text is available.")

    large = message("Large HTML message")
    large.set_content("<html><body>" + "x" * 1_000_100 + "</body></html>", subtype="html")

    details = message("Synthetic delivery details")
    details.replace_header("From", str(Address("Sender <img id=synthetic-unsafe>", "sender", "example.test")))
    recipients = (
        Address("ليلى", "layla", "example.test"),
        Address("QA Two", "qa2", "example.test"),
    )
    details.replace_header("To", ", ".join(str(address) for address in recipients))
    details["Cc"] = str(Address("Copy QA", "copy", "example.test"))
    details["Bcc"] = str(Address("Blind QA", "blind", "example.test"))
    details["Reply-To"] = str(Address("Support", "reply", "example.test"))
    details.set_content("Synthetic delivery details body.")
    details.add_alternative('<html><body><img src="cid:logo@example.test" alt="Logo"></body></html>', subtype="html")
    details.get_payload()[-1].add_related(
        base64.b64decode("R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw=="),
        maintype="image",
        subtype="gif",
        cid="<logo@example.test>",
        filename="logo.gif",
        disposition="inline",
    )
    details.add_attachment("Synthetic attachment content\n", subtype="plain", filename="café.txt")

    missing = message("Missing recipient headers")
    del missing["To"]
    missing.set_content("No To header in this message.")

    with smtplib.SMTP("127.0.0.1", args.smtp_port, timeout=15) as smtp:
        for fixture in (security, html_only, plain, large):
            smtp.send_message(fixture)
        smtp.sendmail(
            "sender@example.test",
            [
                "layla@example.test",
                "qa2@example.test",
                "copy@example.test",
                "blind@example.test",
                "envelope@example.test",
            ],
            details.as_bytes(),
        )
        smtp.sendmail("sender@example.test", ["hidden@example.test"], missing.as_bytes())
    print("Seeded six synthetic messages in the local SMTP instance.")


if __name__ == "__main__":
    main()
