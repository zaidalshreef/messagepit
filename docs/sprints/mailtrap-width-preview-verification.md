# Mailtrap comparison and email preview widths

Date: 13 November 2026. Starting candidate: `fd7d71a` plus this change.

[Mailtrap's sandbox guide](https://docs.mailtrap.io/getting-started/email-sandbox) organizes work around projects and sandboxes, with integration settings next to the inbox. Its [template inspector](https://docs.mailtrap.io/email-sandbox/testing/email-template) brings rendered, plain-text and source views together and offers device-width controls and compatibility analysis. MIM DevLab already has scoped projects, environments, connection guidance and these three message views. This change adds Fit, 768-pixel tablet and 375-pixel phone widths to its scoped HTML preview.

- **FAIL, then PASS:** The synthetic browser check first found no preview-width controls. On rerun, the iframe's actual inner viewport measured 768 and 375 pixels, and a CSS media query changed accordingly. The controls expose their selected state, work with Enter, and retain the width when switching between preview and text.
- **PASS:** The preview remains in an opaque-origin sandbox. The existing scoped HTML-preview browser fixture passed its selected active-content, source, plain-text, inline-image, size-limit and mobile selection checks.
- **PASS:** At a 320-pixel Chromium viewport in Arabic/RTL dark mode, the preview scrolls within its own region without page-level horizontal overflow. Frontend lint and build passed. These are selected checks, not a complete accessibility or browser audit.

The first keyboard assertion read the iframe width before the asynchronous resize had completed. The corrected check waits for the selected size, then verifies the iframe viewport and media query.

The viewport presets test browser widths only; they do not emulate Gmail, Outlook or another email client's rendering engine. A viewport wider than the available pane requires horizontal scrolling. External images, links and forms remain disabled in the preview. The later [inspection report follow-up](email-inspection-report-verification.md) replaces the raw-only display; real-client screenshots and broader mobile testing remain open.

To repeat the browser checks, start a fresh isolated open workspace with HTTP on `8043` and SMTP on `1043`. The seeder adds synthetic messages and must not be used against an existing workspace:

```sh
python3 scripts/fixtures/scoped-html-preview-seed.py --smtp-port 1043
playwright-cli -s=mailtrap-width open http://127.0.0.1:8043/
playwright-cli -s=mailtrap-width run-code --filename scripts/fixtures/scoped-email-width.browser.js
playwright-cli -s=mailtrap-width close
```
