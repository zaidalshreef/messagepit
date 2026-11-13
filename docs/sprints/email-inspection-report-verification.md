# Scoped email inspection report

Date: 13 November 2026. Starting candidate: `fd6dfd9` plus this change. All captures and users were synthetic.

At this checkpoint, the scoped inbox placed header and HTML-check actions above the email preview. The later [email workspace follow-up](mailtrap-email-workspace-verification.md) groups those reports with the message views. Headers are shown as searchable names and values, including repeated values. The HTML check shows its returned counts and estimated support percentages, expandable findings, affected client results and notes. Supported clients can be revealed separately, and the original JSON remains available. These are estimates from bundled data, not real-client rendering or a delivery guarantee.

- **FAIL, then PASS:** The baseline browser test found only raw JSON. The rerun inspected actual SMTP captures and checker results, filtered headers by value, retained repeated values, and opened findings with the keyboard. A zero-check synthetic result did not display a support percentage; a malformed findings field displayed an unavailable state and retained the raw response.
- **PASS:** Selected hostile synthetic header and checker strings remained text. An injected failure cleared the previous report, and a delayed response did not appear after selecting a different message. Chromium checks covered 320-pixel Arabic/RTL dark layout and selected-button text contrast in light and dark modes.
- **PASS:** The existing scoped HTML-preview and width-preview browser fixtures passed after the final UI change. The scoped authorization, record-access and HTML-check network/cancellation tests passed in a separate network-isolated Go container. Frontend lint and build passed.

An initial focused Go run was mistakenly executed inside the browser fixture container with its `MP_DATABASE` inherited. A test helper cleared synthetic messages from that fixture; no user-preview database was mounted there. The browser checks consequently failed to find their fixtures. A new isolated database was seeded and the checks were rerun, with Go tests in a separate container. The later [test-database isolation fix](test-database-isolation-verification.md) changes the affected helpers' defaults. An existing preview fixture also had an ambiguous text selector when both the list and the detail were visible; it was scoped to the detail and passed. Early client-detail and contrast assertions needed to wait for the details toggle and button color transition; the final checks use those waits.

The checker description and notes are rendered as sanitized text. Other browsers, physical mobile devices, a complete accessibility review, and broader compatibility-data validation remain open. The legacy mailbox's separate inspector is unchanged.

To repeat the browser check, start a fresh isolated open workspace with HTTP on `8043` and SMTP on `1043`; the seeder adds synthetic messages and must not target an existing workspace:

```sh
python3 scripts/fixtures/scoped-html-preview-seed.py --smtp-port 1043
playwright-cli -s=email-inspection open http://127.0.0.1:8043/
playwright-cli -s=email-inspection run-code --filename scripts/fixtures/scoped-email-inspection.browser.js
playwright-cli -s=email-inspection close
```
