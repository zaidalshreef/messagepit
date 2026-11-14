# Attachment content IDs in local email capture

The local JSON email adapter accepts an ASCII attachment `ContentID` with or without the `cid:` prefix. DevLab writes an unprefixed value as a regular attachment with a `Content-ID` header; the existing `cid:` form keeps its inline MIME disposition. This is DevLab's local classification, not a claim about how an external provider classifies every attachment. Empty IDs after the prefix, spaces, control characters, non-ASCII characters and angle brackets are rejected. Omitting the field keeps the existing ordinary attachment behavior.

The [provider's attachment validation note](https://postmarkapp.com/updates) gives an unprefixed ID as valid and calls for ASCII without spaces. Its [sending guide](https://postmarkapp.com/developer/user-guide/send-email-with-api) shows `cid:` in an HTML inline reference. This change covers those selected forms without claiming complete content-ID or provider parity. Messages are captured locally; no email is delivered.

- **FAIL, then PASS:** a valid unprefixed ID was rejected, while a non-ASCII prefixed ID was accepted. Focused handler checks now cover both forms, decoded bytes and MIME disposition, malformed IDs, mixed batches, template batches, role and environment scope, and recovery.
- **PASS:** a separately captured unprefixed ID pointing to disguised SVG content remains subject to the existing preview's content sniffing and environment checks. Browser, rqlite, deployed clients and full-repository regression remain unverified.

## Separate known read issue

On starting commit `56820e4`, one inline attachment can be listed twice by both `GET /messages/outbound/{MessageID}/details` and `GET /messages/outbound?count=10&offset=0`. An isolated SQLite handler reproduced it by posting this synthetic message, then querying with an authorized viewer credential and the returned ID:

```json
{"From":"sender@example.test","To":"to@example.test","HtmlBody":"<img src=\"cid:inline-1\">","Attachments":[{"Name":"inline.txt","Content":"eA==","ContentType":"application/octet-stream","ContentID":"cid:inline-1"}]}
```

Both responses showed `Attachments: ["inline.txt", "inline.txt"]` for that one part. The inline-ID branch was tested against the original source using a Go overlay; the new unprefixed-ID behavior is not required to reproduce it. A [separate follow-up](email-attachment-summary.md) fixes the read-summary defect.
