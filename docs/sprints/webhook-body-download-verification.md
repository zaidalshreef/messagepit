# Original webhook body download

Date: 13 November 2026. Starting candidate: `43ddbee` plus this change. All accounts, captures and destinations were synthetic.

- **FAIL, then PASS — original bytes:** The scoped and standalone body routes initially returned 405. The rerun returns exact bytes, including invalid UTF-8, NUL and HTML-like content, as a non-cacheable `application/octet-stream` attachment with `nosniff` and a sandbox policy. Empty bodies return an empty download. The JSON detail reports whether the original bytes are valid UTF-8.
- **PASS — access:** Scoped tests cover authorized viewers and service tokens, wrong environments and records, missing IDs, and the forbidden `latest` shortcut. Gated reads cover grant removal, disabled accounts, session-version changes, token revocation and expiry, ownership changes, cancellation and sign-out. The legacy route is administrator-only in local-account mode and was tested with sign-out during a read.
- **FAIL, then PASS — replay:** The previous legacy browser replay converted a synthetic binary POST body to altered text; the prior code also excluded OPTIONS bodies. The selected Chromium rerun sent original bytes for both methods to a same-origin test interceptor. It did not send a replay when the original body read failed or the selected capture changed. GET and HEAD captures with bodies cannot be replayed by browser Fetch and are explicitly disabled.
- **FAIL, then PASS — previews:** Invalid UTF-8 snippets were previously shown with replacement characters; a standalone rqlite run also reported a replaced snippet as valid. Focused SQLite and rqlite reruns report the original snippet's status, including a Unicode character split at the 250-byte boundary. The UI omits previews containing invalid UTF-8 or non-text control characters and offers the original-byte download.
- **PASS:** A real Chromium download preserved synthetic binary and control-byte payloads, and a viewer could not download another project's body. Desktop and 320-pixel Arabic/RTL dark views were inspected. Frontend lint and build, JavaScript text checks, the full Go suite and Go vet passed.
- **PASS — standalone and open workspace:** Separate isolated Chromium sessions captured synthetic binary bodies and downloaded the original bytes in both modes. The standalone replay check used a same-origin test interceptor.
- **PASS — standalone rqlite:** An isolated rqlite 10.6.4 node and source-mounted app captured and downloaded a binary webhook byte-for-byte. The node and app were removed. An initial fixture invocation accidentally omitted interactive stdin for its Python probe and did not run that probe; the corrected invocation and the original failing summary test were rerun.

The JSON body remains a string and may contain replacement characters for invalid UTF-8; use the download route for the original bytes. Binary bodies are not rendered inline. Browser replay uses only the method, body and content type, and the default content security policy permits same-origin connections; no scoped server-side replay or callback destination policy is claimed. rqlite legacy rows with inconsistent stored byte counts can make snippet classification conservative or ambiguous. Other browsers, physical mobile devices and arbitrary MIME/client compatibility remain open.

For the browser fixture, use a fresh isolated local-account database with UI on `8040`, webhook capture on `1841` and the synthetic administrator password `synthetic-body-admin-password`. The fixture creates synthetic users, projects, tokens and captures; do not run it against an existing workspace.

```sh
playwright-cli -s=webhook-body open http://127.0.0.1:8040/
playwright-cli -s=webhook-body run-code --filename scripts/fixtures/scoped-webhook-body.browser.js
playwright-cli -s=webhook-body close
node --test scripts/fixtures/webhook-text.test.js
```
