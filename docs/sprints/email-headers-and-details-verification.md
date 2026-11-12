# Email headers and scoped inspection

Date: 12 November 2026. Starting candidate: `13c841a` plus this change.

## Findings and reruns

- **FAIL, then PASS — captured Bcc:** A synthetic SMTP message with LF-only header lines, an existing Bcc field, and an additional envelope-only recipient was accepted but omitted the additional recipient from the captured message. An empty Bcc field also produced a duplicate. The same SMTP fixture now exposes both recipients; focused standalone and scoped capture tests also pass.
- **FAIL, then PASS — release privacy:** The standalone release handler was exercised against a synthetic loopback SMTP receiver. Before the fix, duplicate Bcc fields survived a CRLF release, and LF-only fields survived as well. The rerun removed all Bcc fields while preserving the intended SMTP envelope and body. No external mail was sent.
- **FAIL, then PASS — header editing:** Focused tests cover CRLF, LF and mixed line endings, folded and duplicate fields, an empty field, an unrelated 70 KiB header, header-only messages, malformed messages, and byte-for-byte body preservation. The shared helpers now operate on original header bytes and stop before the body. They also no longer log the removed header contents.
- **FAIL, then PASS — scoped inbox:** The baseline showed only the sender address and hid display names, other recipient fields and embedded files. A Chromium rerun shows From, To, Cc, Bcc and Reply-To when available, lists attachments and embedded files with their sizes, and downloads both through scoped endpoints. A display name containing HTML-like text remained text. A message without a To address showed an explicit unavailable state rather than retaining the previous record's files.
- **PASS:** The inline-file API test confirms an authorized viewer receives a protected download and an ungranted principal receives 404. Existing cross-project content tests and the complete Go suite passed locally. Browser checks covered a selected 320-pixel Arabic/RTL dark view and the existing HTML preview workflow; frontend lint and build passed.

The SMTP behavior above applies to newly captured messages. A recipient not recorded in an older capture cannot be recovered from that message alone. Parser behavior for duplicate or malformed recipient fields and broader browser, MIME, and accessibility coverage remain open. At this checkpoint CID-linked files could be downloaded but not rendered; the later [CID preview follow-up](scoped-cid-preview-verification.md) adds selected embedded images.

## Repeat the browser checks

Use a fresh isolated open-workspace instance on loopback. The shared synthetic fixture seeder adds six messages and must not be pointed at an existing workspace. With HTTP on `8035` and SMTP on `1035`:

```sh
python3 scripts/fixtures/scoped-html-preview-seed.py --smtp-port 1035
playwright-cli -s=email-details open http://127.0.0.1:8035/
playwright-cli -s=email-details run-code --filename scripts/fixtures/scoped-email-details.browser.js
playwright-cli -s=email-details close
```

The browser check expects a fresh English session and an otherwise empty synthetic workspace. See [the HTML-preview evidence](scoped-html-preview-verification.md) for its separate content-isolation checks.
