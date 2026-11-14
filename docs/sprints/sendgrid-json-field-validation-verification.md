# SendGrid-shaped JSON field validation

Date: 14 November 2026. Starting candidate: `fb282e7` plus this change. Tests used synthetic messages and local capture only.

The existing duplicate checks on the request object, each personalization and selected mail settings now use Unicode simple case folding, matching [Go's case-insensitive JSON struct-field matching](https://pkg.go.dev/encoding/json#Unmarshal). Both local email adapters reuse this folding function but retain their previous traversal rules. SendGrid-shaped application metadata and template-model objects remain case-sensitive; their keys are not folded by this check.

- **FAIL, then PASS:** in standalone, open and local-account workspaces, requests with `subject` and `ſubject` were accepted and captured despite the ambiguity. A request containing `sandbox_mode: {"enable": true}` followed by `ſandbox_mode: {"enable": false}` was also accepted and captured one message instead of remaining validation-only. The unchanged request and capture assertions now return HTTP 400 and store nothing. An ambiguous later personalization is rejected without capturing earlier personalizations.
- **PASS:** a valid enabled sandbox request still stores nothing, and a normal retry captures an Arabic message with distinct case-sensitive application metadata. A scoped template retains distinct model names, including Unicode fold equivalents. Viewer denial and another environment's isolation were checked. The initial metadata fixture compared the decoded text without accounting for a trailing newline; its corrected assertion passed.
- **PASS:** the SendGrid, Postmark and shared email-adapter Go package tests passed in a network-disabled container using the existing cache.

At this checkpoint, nested typed objects had not yet been checked; the follow-up below addresses those selected objects. Neither checkpoint establishes broader provider parity, live provider behavior, other SDK versions, full application regression or deployed-runtime behavior.

## Nested typed-object follow-up

Starting candidate: `6bcce9a`. The existing request check now also inspects each sender, reply-to, To/Cc/Bcc address, content part and attachment object that is decoded into a struct. Duplicate names within one such object use the same Unicode folding rule as the surrounding request. Omitted and null values retain their existing validation behavior. Different objects may use the same field names, and the supported `content_id` and `contentId` aliases retain their existing conflict checks.

- **FAIL, then PASS:** sender, reply-to and list, personalized sender, To/Cc/Bcc, content and attachment duplicates returned HTTP 202 and created captures in all three local modes. A future-dated request with an ambiguous later recipient also created a scheduled job. The unchanged cases now return HTTP 400 without adding captures or queued jobs, including an ambiguous later personalization.
- **PASS:** authorized retries capture both intended personalizations, preserve a Unicode attachment name and keep distinct case-sensitive application metadata. The focused checks also cover viewer denial, another environment's isolation and the existing separate content-ID aliases. Existing template-data checks remain part of the SendGrid package regression.
- **PASS:** the complete `internal/sendgrid` Go package passed in a network-disabled container using existing dependencies, including its existing size, scheduling and template tests.
- **Limits:** the check is not a general recursive JSON duplicate validator. Application-defined `custom_args`, `dynamic_template_data`, `substitutions` and custom-header maps retain their own existing parsing and validation rules; unknown nested values are not traversed. Live providers, full application regression and deployed runtimes were not tested.
