# Personalized prebuilt email captures

Status: **verified local workflow**, 14 November 2026. The candidate is `4ce85c7` plus this change. This is a bounded workflow, not complete provider parity or release acceptance.

## Outcome

An application can upload a prebuilt MIME email and a recipient-variable map to the existing local email listener. DevLab creates one personalized capture per envelope To recipient in the same inbox and preserves binary attachments. The existing single-capture behavior remains unchanged when no recipient variables are supplied.

## Contract

- Accept `recipient-variables` as the multipart field or as one `X-Mailgun-Recipient-Variables` header in the uploaded MIME. If both are present, merge by recipient and key, with the MIME header taking precedence. Reject duplicate fields or headers, ambiguous addresses, malformed data, unknown recipient keys and referenced missing values. Remove the private recipient map from every captured message.
- Treat the form's `to` fields as the individualized envelope recipients. The special whole-field `%recipient%` can select addresses from the map. Each capture has a single To header for its recipient; Cc and Bcc are shared, with Bcc retained only in envelope metadata. Reject an envelope address also appearing as Cc/Bcc and reject Resent recipient headers for personalized requests until those roles have an independently verified contract.
- Use the existing one-pass `%recipient.key%` and built-in substitutions in supported message headers and text/plain or text/html body parts, including nested multipart/alternative and common base64 and quoted-printable text. Preserve named and attachment-disposition files, identified inline files, multipart preambles and epilogues. Preserve untouched headers and parts when possible; changed text is represented as UTF-8. Existing signatures may no longer validate after personalization. Reject unsupported or malformed encodings, unsafe header output, ambiguous structural headers and unsupported MIME variable containers in personalized requests before storage instead of capturing misleading results. Top-level variable containers are also rejected on the unpersonalized path.
- Reuse existing environment selection, credential recheck, correlation, tag, body, part-count and batch limits. Validate and prepare the entire batch before writing. Scoped writes are atomic; standalone storage retains its documented per-message partial-failure behavior. No message is delivered externally.

## Verification and retained failures

- **FAIL, then PASS:** the prebuilt MIME endpoint initially rejected a recipient-variable batch. The same synthetic request now creates separate To captures with personalized headers, nested text and HTML, private-variable removal, shared Cc/Bcc, tags, correlation and byte-preserved attachments and multipart boundaries.
- **FAIL, then PASS:** an extended non-UTF-8 filename caused a text attachment to be treated as a message body and changed. The same RFC 2231 filename cases now retain their original bytes. A visible Cc recipient was also duplicated in Bcc metadata; the rerun keeps the visible recipient without a duplicate blind copy. Empty recipient fields now preserve the previous single-message endpoint's behavior.
- **FAIL, then PASS:** a substituted Bcc display name could exceed the existing address-size bound. The expanded value is now checked before storage, and the focused test rejects it without capture.
- **PASS:** SQLite tests cover header/form precedence, encoded headers, UTF-8 and ISO-8859-1 text, base64 and quoted-printable content, malformed input, unsupported containers, address-role ambiguity, 1,000 recipients, 1,001-recipient rejection, expanded batch and attachment limits, scoped rollback, in-flight credential revocation and retry. Standalone storage failure may leave earlier captures, as documented.
- **PASS:** the official Node SDK 8.2.2 submitted synthetic MIME batches to disposable source-mounted open and local-account instances, checking precedence, attachments, recipient privacy, credentials and environment scope. Chromium inspected separate captures, raw-message privacy and selected Arabic/dark mobile-width layout in both modes. These tests do not establish other browsers, physical-device behavior or remote provider parity.
- **PASS:** Go 1.25.14 `go test -count=1 ./...`, `go vet ./...`, focused race tests and frontend lint passed. An isolated standalone rqlite verifier ran the new batch, partial failure and recovery scenario three times against `rqlite/rqlite@sha256:f9a1d17e4e0589c9ed9eee88f9cacb8eb45dc645bcd12051d00b1e6111035226`; database identity and cleanup passed.
- **PASS:** the source-mounted preview restarted after an integrity-checked private SQLite backup; readiness returned and schema and contents matched across all 24 tables. The restart may invalidate in-memory sessions. No application image was rebuilt.

## Scope and remaining work

The [documented batch format](https://documentation.mailgun.com/docs/mailgun/user-manual/sending-messages/batch-sending) and [MIME endpoint reference](https://documentation.mailgun.com/docs/mailgun/api-reference/send/mailgun/messages/post-v3--domain-name--messages-mime) informed the request shape. A later [SMTP workflow](smtp-recipient-variables-workflow.md) reuses this renderer. Independent Cc/Bcc captures, variable-container MIME formats and broader provider behavior remain open. No real email is sent. The requested complete redesign and the wider platform plan remain open in the [backlog](platform-foundation-tasks.md).
