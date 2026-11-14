# SendGrid-shaped JSON field validation

Date: 14 November 2026. Starting candidate: `fb282e7` plus this change. Tests used synthetic messages and local capture only.

The existing duplicate checks on the request object, each personalization and selected mail settings now use Unicode simple case folding, matching [Go's case-insensitive JSON struct-field matching](https://pkg.go.dev/encoding/json#Unmarshal). Both local email adapters reuse this folding function but retain their previous traversal rules. SendGrid-shaped application metadata and template-model objects remain case-sensitive; their keys are not folded by this check.

- **FAIL, then PASS:** in standalone, open and local-account workspaces, requests with `subject` and `ſubject` were accepted and captured despite the ambiguity. A request containing `sandbox_mode: {"enable": true}` followed by `ſandbox_mode: {"enable": false}` was also accepted and captured one message instead of remaining validation-only. The unchanged request and capture assertions now return HTTP 400 and store nothing. An ambiguous later personalization is rejected without capturing earlier personalizations.
- **PASS:** a valid enabled sandbox request still stores nothing, and a normal retry captures an Arabic message with distinct case-sensitive application metadata. A scoped template retains distinct model names, including Unicode fold equivalents. Viewer denial and another environment's isolation were checked. The initial metadata fixture compared the decoded text without accounting for a trailing newline; its corrected assertion passed.
- **PASS:** the SendGrid, Postmark and shared email-adapter Go package tests passed in a network-disabled container using the existing cache.

This change does not add recursive duplicate-field checks to SendGrid-shaped address, content or attachment objects; those nested fields remain a separate limitation. It does not establish broader provider parity, live provider behavior, other SDK versions, full application regression or deployed-runtime behavior.
