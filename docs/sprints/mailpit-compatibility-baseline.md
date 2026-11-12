# Mailpit compatibility baseline

On 12 November 2026, a synthetic SMTP/MIME fixture was sent to isolated standalone instances of MIM DevLab at `05d110d` and Mailpit `v1.33.1` (`3bc38efc5c4687659b9099eb2c8d8f6e76113f11`). The upstream macOS ARM64 release archive was verified against its GitHub release SHA-256, `15703838762355d42befeb1c942f3a5cc53bcf1fa3ba6abc216a05dd254a8ac2`. Both instances accepted the SMTP envelope and exposed the message through `GET /api/v1/message/latest`.

- **FAIL — Bcc preservation:** with an existing Bcc header and a second envelope-only recipient, Mailpit exposed both blind recipients. DevLab exposed only the original recipient and produced a malformed leading comma in the raw Bcc header.
- **FAIL — encoded attachment filename:** Mailpit exposed the attachment named `café.txt` from an RFC 2231 `iso-8859-1` filename parameter. DevLab omitted the attachment from its message response.
- **PASS, limited scope:** the tested sender display name, subject, text body and empty-mailbox `latest` response agreed. This is not a complete SMTP, MIME or upstream API compatibility matrix.

The isolated test processes were stopped after the comparison. The synthetic fixture, upstream checkout and response samples were retained in the local `mailpit-upstream-v1.33.1.JU7sae` working directory.

## Focused rerun

On the same date, the changes based on `c427f14` corrected Bcc header composition and adapted Mailpit's RFC 2231 media-parameter handling to the existing enmime version. The same standalone SMTP/API fixture was rerun against the same upstream release and a fresh source-mounted DevLab instance. Both accepted the message, returned both Bcc recipients, and exposed the `café.txt` attachment with matching type and size. The checked sender, recipient, subject, body and response statuses also matched. Rerun output is retained in `../mailpit-compat-rerun.TrALO0/results.jsonl`; Received headers differed as expected for the separate hosts.

- **PASS:** Regression tests cover existing and envelope-only Bcc recipients in standalone and scoped storage. MIME tests cover ISO-8859-1, Windows-1252, UTF-8, continuations, a content-type name and a plain filename, including inspection, search, download bytes and unchanged raw email. Malformed continuations retain the existing parser's result.
- **PASS:** A separate local-account instance accepted authenticated SMTP into one project. Its authorized user could inspect, search and download the attachment; a user assigned to another project received 404, and anonymous access received 401. Scoped active attachments remained downloads with content sniffing disabled, including a filename containing encoded CR/LF characters.
- **PASS:** The complete Go suite ran with `go test ./... -count=1` in an isolated container. Existing messages are reparsed on inspection; the existing `reindex` command updates filename search text for older messages. A synthetic older-index fixture verified that recovery.

These checks close the two observed fixture failures, not the complete SMTP, MIME, browser, or upstream compatibility scope. The older enmime version does not provide Mailpit's newer MIME-part-count option; this change does not add that separate limit.

The Bcc fix applies to new captures. A missing envelope recipient cannot be reconstructed from an older captured email alone if it was not stored in that email.
