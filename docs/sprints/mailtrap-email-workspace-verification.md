# Mailtrap-inspired email workspace

Date: 13 November 2026. Starting candidate: `93bba49` plus this change.

[Mailtrap's sandbox guide](https://docs.mailtrap.io/getting-started/email-sandbox) puts integration guidance alongside a project's sandbox, and its [template inspector](https://docs.mailtrap.io/email-sandbox/testing/email-template) groups the rendered message with text, source and technical checks. MIM DevLab keeps its own MIM-referenced identity while adopting one labeled selector for the scoped email views. Preview is selected for HTML messages; plain text is selected when HTML is absent. The raw download remains beside the subject.

- **PASS:** A disposable open workspace with synthetic SMTP captures showed the selector, rendered preview, plain text, HTML source, headers, web addresses and HTML compatibility. Switching directly between reports removed the previous result. The selected phone width survived a round trip through inspection.
- **PASS:** A deliberately delayed header request was canceled when another view was selected; its stale response did not appear. A failed HTML check offered a retry, and a delayed check did not appear under a different message. Existing preview, width, inspection and address fixtures passed, including selected safe-rendering, light/dark contrast, keyboard, Arabic/RTL and 320-pixel layout cases.
- **PASS:** A separate synthetic local-account runtime captured emails in two projects. A viewer saw the granted project's address and received 404 for another project and a mismatched record. No application image was rebuilt.
- **PASS:** Frontend build and lint passed. The design detector reported 59 advisories and two warnings, all on existing stylesheet declarations; the warnings concern the existing Bootstrap icon and Courier font declarations. These findings are not a complete accessibility assessment.
- **PASS:** Before restarting the existing local preview, a restricted SQLite online backup passed its integrity check. After the previously tested additive callback-report migration, the preview returned HTTP 200, its database integrity check passed, the rows in the 20 existing tables checked matched the backup and the schema marker changed as expected, and the served JavaScript matched the current build.

The first authenticated fixture startup used an invalid empty SMTP bind and failed. A later readiness probe also treated the expected unauthenticated HTTP 401 as failure; the corrected probe and browser test passed. An initial lint run rejected empty catch blocks in the cancellation fixtures; comments were added and the same lint check passed.

Device-width controls change the browser viewport of the sandboxed preview; they do not emulate a real email client's rendering engine. Actual mobile devices, other browsers, full accessibility and complete Arabic localization remain open. These checks do not establish complete Mailtrap feature parity.

To repeat the open-workspace checks, start a fresh isolated instance on HTTP `8050` and SMTP `1050`; the seeder adds synthetic messages and must not target an existing workspace:

```sh
python3 scripts/fixtures/scoped-html-preview-seed.py --smtp-port 1050
playwright-cli -s=email-workspace open http://127.0.0.1:8050/
playwright-cli -s=email-workspace run-code --filename scripts/fixtures/mailtrap-email-workspace.browser.js
playwright-cli -s=email-workspace close
```
