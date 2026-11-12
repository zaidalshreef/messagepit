# Scoped literal search: local verification

Snapshot: 12 November 2026. These checks use synthetic records and local SQLite. They cover literal matching and selected authorization and pagination cases, not the full search matrix.

- **Initial failure:** searching a project for `%`, `_`, or Arabic text containing both returned a similar nonmatching SMS and webhook because those characters were interpreted as SQL wildcards. After the first correction, the same issue was reproduced in scoped email text and subject filters.
- **Focused rerun — PASS:** scoped email, SMS and webhook searches treat `%`, `_` and backslashes as literal text. Positive and negative email filters were checked for subject, sender, recipients, reply-to, addressed and message ID. Arabic text, ASCII case matching, two-page counts and another environment's matching records were included. Separate standalone tests confirm the previous wildcard behavior remains available there.
- **API and browser — PASS:** scoped per-channel and combined APIs returned only the expected record and rejected an ungranted user. A bind-mounted development container captured synthetic email, SMS and webhook pairs. In an isolated browser, the **All** search for `needle_100%` returned exactly one record from each channel and excluded the similarly named decoys. No application image was rebuilt for the drill.
- **Automated checks — PASS:** the full `go test -count=1 ./...` suite, `go vet ./...`, and focused storage and API race checks passed on the change.

Offset pagination can still shift when captures are inserted or deleted during browsing. Equal timestamps, broader Unicode case behavior, malformed MIME and cross-backend search compatibility need separate verification; this slice does not establish the full M3.4 checkpoint.
