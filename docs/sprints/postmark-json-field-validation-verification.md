# Email client JSON field validation

Date: 14 November 2026. Starting candidate: `b46be3b` plus this change. This is a local simulation; no real mail was sent.

The adapter rejects duplicate JSON object names before decoding a message. The check now uses Unicode simple case folding, consistent with [Go's case-insensitive matching of JSON object names to struct fields](https://pkg.go.dev/encoding/json#Unmarshal). Previously, for example, `Subject` and `ſubject` were treated as different names by the validation even though the later field could overwrite the earlier one during decoding.

This remains a local input rule, not a claim about an external service. It applies recursively to each object, including application metadata and template models: Unicode simple-fold equivalents in the same object are rejected. The same name in separate objects and ordinary Arabic and other noncolliding Unicode names remain accepted. Existing JSON depth and node limits, credentials, environment scope and ordered per-message batch errors remain in place.

- **FAIL, then PASS:** focused tests initially reproduced HTTP 200 for the ambiguous subject in standalone, open and local-account workspaces, and for a duplicate template alias. The rerun rejects both. It also covers escaped names, Kelvin and Greek case-fold variants, nested keys and validation-limit recovery.
- **PASS:** the local adapter package tests cover single and template requests, accepted items around a rejected batch item, Arabic capture, viewer denial and another environment's isolation. The complete `internal/postmark` Go test package passed in a network-disabled container using existing dependencies.
- **Not verified:** other client SDK versions, live provider behavior, full application regression or deployment. No browser or preview restart was needed for this backend-only change.
