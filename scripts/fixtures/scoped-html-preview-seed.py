#!/usr/bin/env python3
"""Seed a fresh, isolated local SMTP instance for scoped-html-preview.browser.js."""

import argparse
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

    with smtplib.SMTP("127.0.0.1", args.smtp_port, timeout=15) as smtp:
        for fixture in (security, html_only, plain, large):
            smtp.send_message(fixture)
    print("Seeded four synthetic messages in the local SMTP instance.")


if __name__ == "__main__":
    main()
