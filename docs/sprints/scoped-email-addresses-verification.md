# Scoped email web-address inspection

Date: 13 November 2026. Starting candidate: `1626906` plus this change. All emails, addresses, users and destinations were synthetic.

The project inbox can list and filter detected HTTP(S) addresses from the selected email's text, HTML anchors, image sources and stylesheet links. The addresses are displayed as text; the scoped extraction API does not contact destinations. It returns at most 200 distinct addresses and reports an incomplete scan if a source exceeds 1 MiB or further distinct addresses are found. The raw email remains available for inspection.

- **FAIL, then PASS:** The scoped route initially returned 405 and the inbox had no address view. The rerun returned scoped results with `Cache-Control: no-store`, and Chromium displayed and filtered addresses from real local SMTP captures.
- **FAIL, then PASS:** Initial text extraction shortened an Arabic and emoji URL and missed an angle-bracketed Arabic host. Focused reruns preserved those selected forms and a URL at the beginning of a text body. An intermediate implementation also expanded legacy link-check detection; the final change keeps the legacy detector's behavior and adds the Unicode-aware logic only to the scoped, non-contacting extraction.
- **PASS:** Two-project tests covered authorized users, a scoped service token, wrong environments, ungranted users, mismatched record ownership, missing IDs and the forbidden `latest` shortcut. Gated reads covered grant removal, disabled accounts, session-version changes, token revocation and expiry, ownership changes, cancellation and sign-out before the response.
- **PASS:** In a separate local-account browser fixture, an administrator created two projects and scoped synthetic SendGrid captures. A signed-in viewer saw the authorized address in the inbox and received 404 for the other project and for a mismatched environment/record pair.
- **PASS:** A loopback HTTP receiver received no request during selected extraction tests. Browser checks covered text-only output, a synthetic hostile response, filtering, empty and incomplete states, and 320-pixel Arabic/RTL dark layout. Existing email-preview, width and inspection browser fixtures passed.
- **PASS:** Frontend lint and build, the full Go suite, focused race tests and Go vet completed locally in isolated environments. No application image was rebuilt.

This is detection, not a link-status or deliverability check. It does not cover relative URLs, `mailto:`/`tel:`, every CSS or `srcset` form, or every punctuation and international URL case; text extraction can include trailing punctuation. An extracted address can contain a token or other message content and is not redacted. Actual mobile devices, other browsers and complete accessibility coverage remain open. The standalone legacy link checker can contact destinations when used and retains its existing detection behavior.

To repeat the browser check, start a fresh isolated open workspace with HTTP on `8044` and SMTP on `1044`. The seeder adds synthetic messages and must not target an existing workspace:

```sh
python3 scripts/fixtures/scoped-email-links-seed.py --smtp-port 1044
playwright-cli -s=email-links open http://127.0.0.1:8044/
playwright-cli -s=email-links run-code --filename scripts/fixtures/scoped-email-links.browser.js
playwright-cli -s=email-links close
```
