# Scoped webhook inspection

Date: 13 November 2026. Starting candidate: `2ae7832` plus this change. Synthetic captures and local accounts were used in an isolated SQLite database.

- **FAIL, then PASS:** The previous project inbox showed query, headers and body as unlabeled blocks. The browser fixture initially timed out waiting for a request-body heading. The rerun shows the method and path, labeled query string, content type and byte count, followed by the body and individual header values.
- **PASS:** The body remained the exact text returned by the scoped API, including an HTML-like payload that did not create elements or execute. The body region accepted keyboard focus. Switching to an empty-body request removed the previous query and headers and showed an explicit empty state.
- **PASS:** Chromium inspection covered a desktop light view and a 320-pixel Arabic/RTL dark view. Header names and values stack at narrow widths; the selected request remained available after changing language. Frontend lint and build passed.

At this checkpoint, the JSON detail API converted a webhook body to a string, so invalid UTF-8 from arbitrary binary payloads was not available byte-for-byte. A later [body-download follow-up](webhook-body-download-verification.md) adds an original-byte download. Other browsers, physical mobile devices and a complete accessibility review remain open.

To repeat, first run the isolated setup and `scoped-webhook-cors.browser.js` described in [webhook capture verification](webhook-cors-capture-verification.md). Then run `playwright-cli -s=webhook-inspection run-code --filename scripts/fixtures/scoped-webhook-inspection.browser.js` in a fresh browser session opened at `http://127.0.0.1:8038/`. The fixture adds a synthetic empty-body capture to that test database.
