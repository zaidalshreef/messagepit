# Webhook OPTIONS and browser capture

Date: 13 November 2026. Starting candidate: `9bb3e53` plus this change. All accounts, credentials, projects and payloads below were synthetic and confined to loopback.

## Findings and reruns

- **FAIL, then PASS — ordinary OPTIONS:** A request with no preflight headers, only `Origin`, or only `Access-Control-Request-Method` returned 204 and was discarded. In local-account mode, both valid and invalid credentials received that response. The same focused tests now capture ordinary requests under the selected environment, reject missing, invalid and viewer credentials, and preserve the method, path, query, allowed headers and body without the service credential.
- **FAIL, then PASS — open workspace:** An OPTIONS request directed at a selected environment was discarded, and an unknown environment was not rejected. A test-only overlay of the starting handler reproduced both failures; the final handler captures the selected environment and rejects the unknown one. The default environment did not receive the selected project's request.
- **FAIL, then PASS — preflight header:** The response advertised only a wildcard for request headers, although the [Fetch standard](https://fetch.spec.whatwg.org/#cors-non-wildcard-request-header-name) requires `Authorization` to be named explicitly. The response now includes both the wildcard and `Authorization`. A real preflight with `Origin` and `Access-Control-Request-Method` still returns 204 without creating a capture or requiring a bearer credential.
- **FAIL, then PASS — browser workflow:** Before the change, selected Chromium returned 200 for a cross-origin POST, 204 for the ordinary OPTIONS request, and 401 for viewer and invalid capture credentials. It accepted the prior wildcard preflight despite the standards mismatch; this is not evidence that the POST failed in Chromium. The rerun returned 200 for the OPTIONS request, kept preflights and rejected requests out of both projects, denied a viewer access to the second project, found the first project's payload through search, and rendered HTML-like payload text without executing it.
- **PASS:** Focused webhook and scoped-provider tests, the full Go suite, and `go vet ./...` passed. Tests used isolated SQLite databases and source-mounted development containers; no application image was rebuilt.

The listener allows cross-origin requests from any origin and does not enable cross-origin cookie credentials. The actual shared-mode capture still requires an environment-scoped writer token. A change after an authorization check can still race with a response already being sent. These cases do not establish compatibility with every method, content type, proxy, browser or mobile device.

## Repeat the browser check

Use an empty local-account database and an isolated loopback instance with UI on `8038`, webhook capture on `1838`, and the synthetic administrator password `synthetic-webhook-admin-password`. Serve a harmless local page at `http://127.0.0.1:8039/` as a different origin. The browser fixture creates users, projects and credentials in that database; do not run it against an existing workspace.

```sh
playwright-cli -s=webhook-cors open http://127.0.0.1:8038/
playwright-cli -s=webhook-cors run-code --filename scripts/fixtures/scoped-webhook-cors.browser.js
playwright-cli -s=webhook-cors close
```
