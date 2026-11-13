# Project HTTP mocks: first workflow

Status: implemented and locally verified for the bounded workflow below, 13 November 2026. This is one shared MIM DevLab capability, not a separate provider product. It does not complete the broader platform plan.

## User workflow

A developer testing an application needs a predictable response from a dependency that is unavailable or inconvenient to call. In a project environment, they create a rule for an exact HTTP method and path, choose a status, content type and small response body, and point the application's runtime URL at the existing HTTP capture listener. MIM DevLab captures the incoming request in the same environment and returns the configured response. The developer can inspect the request in the existing inbox, [edit the rule](http-mock-edit-verification.md) or remove it when done. Open workspaces require no credentials; local-account workspaces use their existing environment credential.

## Contract

- Project environments own their rules. Viewers can read rules; developers and project administrators can create, edit and delete them. Open-workspace behavior follows the existing open access model. Rule writes and capture use current project or service-token authority, including revocation and in-flight checks. Standalone legacy capture remains unchanged; enable a project workspace to manage mocks.
- Match an exact decoded path and one of GET, POST, PUT, PATCH, DELETE or HEAD. Query strings are captured but do not affect this first match. A method/path pair is unique within an environment; rules in other environments do not match. The existing CORS preflight handling remains unchanged.
- Each rule returns a configured HTTP status from 200 to 599, content type, UTF-8 response body and optional [response headers](http-mock-response-headers-verification.md). Reject invalid values and response bodies over 4 KiB. A body is not permitted for status 204, 205 or 304. Bound the number of rules per environment to 100. The management API and UI expose list, create, edit and delete; duplicate rules are a conflict. Editing uses the previously read rule as a concurrency precondition; see the [edit contract](http-mock-edit-verification.md). Requests with no rule retain the existing HTTP 200 capture behavior.
- Capture and rule selection occur in one scoped storage transaction. A failed or unauthorized capture cannot return a matched response. The response is labeled `X-MIM-DevLab-Mock: matched`; unmatched captures are unchanged. This workflow does not contact or proxy an external service. Existing HTTP/HTTPS listener configuration applies.
- The workspace provides a concise, responsive **API mocks** view with an empty state, create form, existing rules, clear errors and deletion. Use existing components, localization and light/dark themes. The request remains visible through the existing webhook inspector; recording historical response versions is a later capability.

## Implementation choice

[WireMock](https://github.com/wiremock/wiremock) provides mature matching, templating, state and verification and is [Apache-2.0 licensed](https://github.com/wiremock/wiremock/blob/master/LICENSE.txt). For this bounded workflow, extending the existing listener and scoped database avoids a second service, duplicate inbox and separate environment administration. No WireMock code is copied. Its richer capabilities remain useful references; reassess a single canonical engine before implementing advanced matching or state rather than maintaining duplicate mock products.

## Completion checks

Local checks on the working tree based on `9d422e3` used synthetic data and source-mounted development containers:

- **PASS:** Go tests cover create/list/delete, duplicate and 100-rule limits, malformed and oversized inputs, exact method/path matching, query handling, unmatched behavior, status and UTF-8 response bytes, HEAD and CORS. Separate environments do not share rules, viewers cannot write, and valid Unicode escapes round-trip.
- **PASS:** Selected account disablement, password reset, project-role revocation, service-token revocation, expiry and downgrade during a pending write cause no rule to be committed. An injected credential change during deletion rolls back the deletion and credential change. A failed capture never returns a mock response; retry and database restart succeed. An invalid stored response returns an error and succeeds after repair.
- **PASS:** An injected SQLite schema-marker failure leaves neither the new table nor the version marker; retry preserves existing synthetic data. Standalone rqlite remains on its existing schema path: the isolated storage verifier passed its selected repeated tests and cleanup. This does not prove every possible upgrade or rollback.
- **PASS:** Chromium in open and local-account modes created, inspected and deleted a rule, handled a duplicate, invoked matched and unmatched paths and inspected the shared captured request. English/light desktop and Arabic/dark at 320 CSS pixels were exercised; the expected duplicate HTTP 409 was the only browser console error. Automated layout and screenshots are not a substitute for native Arabic, assistive-technology or physical-device review.
- **PASS:** `go test -count=1 ./...`, focused race tests, `go vet ./...`, frontend build and lint, and the scoped OpenAPI regeneration-input check. The design detector reported no findings for the new component.
- **Recovery evidence:** The initial workflow test returned 405 before routes existed. A later malformed-input test returned 201 for a request with ambiguous keys; the corrected decoder rejects ambiguous fields, invalid UTF-8 and unpaired Unicode escapes. A 196-byte content type that normalizes to 562 bytes is now rejected against the 256-byte stored-header bound. Focused reruns passed. A frontend fixture lint error was corrected and lint rerun successfully.
- **Preview:** Before restarting the source-mounted preview at `127.0.0.1:8029`, a consistent SQLite backup passed integrity checks. After startup, all existing table contents matched the backup; only schema version `4.13.0` and an empty mock-rule table were added. The preview returned ready. The restart clears in-memory sessions.

Cookie-setting headers, delays, dynamic or stateful responses, body/header matching, historical response versions and deployed or load-tested behavior remain open. See M8.10 in the [tracker](platform-foundation-tasks.md); the current local checks are not release acceptance.
