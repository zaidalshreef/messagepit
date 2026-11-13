# Editing API mock rules

Date: 13 November 2026. Starting candidate: `022a1b5` plus this change. A developer can edit an existing environment's mock response in the shared DevLab workspace, without deleting and recreating it. The existing rule ID and creation time are retained. Changes to method, path, status, content type and body use the same validation and scope as rule creation. The feature does not contact another service.

The `PUT /api/v1/environments/{env}/mock-rules/{rule}` takes a `rule` object and an `expected` object containing the editable values from the last read, including an empty body. A later addition also includes [response headers](http-mock-response-headers-verification.md) in the snapshot; omitted headers mean an empty list. It returns the updated rule on success; invalid input returns 400, a missing or inaccessible rule returns 404, and a changed rule or duplicate method/path returns 409. Unknown or duplicate fields, malformed Unicode and incomplete expected values are rejected. The update and authorization recheck use the existing SQLite write transaction. A request with an unknown result should be followed by a fresh read before retrying; the UI retains its draft and offers cancellation and refresh. A content snapshot cannot detect a change subsequently reverted to identical values.

For example, after listing a rule whose current response is `503` and `unavailable`, submit this JSON to its update endpoint:

```json
{
  "rule": {"method": "GET", "path": "/catalog", "status": 200, "content_type": "text/plain", "body": "ready"},
  "expected": {"method": "GET", "path": "/catalog", "status": 503, "content_type": "text/plain", "body": "unavailable"}
}
```

Use an authorized developer session or environment credential in local-account mode. Open workspaces follow their existing unauthenticated behavior.

- **FAIL, then PASS:** The initial focused API test returned 405 because editing was unavailable. The completed checks cover open and local-account workspaces, preserved identity, changed match and response, stale and duplicate conflicts, malformed input, viewers, guessed IDs and another environment. An injected database failure left the original rule active; removing it allowed a successful retry and database restart preserved the update.
- **PASS:** Two different edits using the same snapshot yielded one success and one conflict. Selected concurrent captures during repeated edits received a complete old or new response. Focused race tests also cover selected account disablement, password reset, project-role and token changes during request-body reading, and an injected in-transaction token revocation that rolls back both the change and revocation. These are single-process SQLite checks, not multi-process or deployed load acceptance.
- **FAIL, then PASS:** An initial browser fixture checked for an edit button before the asynchronous rule list finished loading. After waiting for the list, Chromium checks passed in disposable open and local-account workspaces: editing and invoking the new response, stale and duplicate conflicts, deleted-rule and network-failure recovery, preserved drafts, viewer access, keyboard focus, and selected Arabic/dark mobile layouts. The original create, capture and delete browser workflow also passed in both modes. The last error-copy and focus checks were functional reruns after the bounded screenshot review.
- **PASS:** Frontend build/lint, `go vet`, the full Go suite, focused race checks, and scoped OpenAPI overlay/published-schema checks passed locally. The full Go suite preceded the final UI-only error-copy change and additional tests; focused server race and browser reruns covered the affected behavior afterward. The complete external Swagger generator was not run. No application image was rebuilt.
- **PASS:** The source-mounted preview was restarted after a private integrity-checked SQLite backup. Before and after snapshots matched the schema and all 23 tables; readiness, the new interface labels and the published update operation were verified. No synthetic records were added to the preview. Restarting can clear in-memory sessions.

All browser and concurrency data was synthetic and confined to disposable workspaces. Logs and screenshots are retained in the sibling `http-mock-edit-evidence` directory. Cookie-setting headers, richer matching, delays, response history, physical-device accessibility and the wider platform redesign remain open.
