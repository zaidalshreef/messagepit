# Repeated email recipient fields

Captured messages can contain multiple To, Cc or Bcc fields. The inbox now
combines the parsed recipients from each occurrence in field order. The original
stored fields are preserved, and new captures index all occurrences for free
text and recipient-field search. SMTP compares the envelope with every
parseable occurrence before adding envelope-only recipients to the first Bcc
field. This avoids treating a visible recipient from a later field as blind.
[The obsolete-field guidance in RFC 5322](https://www.rfc-editor.org/rfc/rfc5322.html#section-4.5.3)
describes combining destination address fields.

A message whose Bcc recipients are stored separately from MIME retains that
explicit list. SMTP callbacks continue to use the SMTP envelope. When a
capture has no explicit callback recipients, its existing header-derived
callback behavior now includes the parsed repeated fields; quoted addresses
still require proof from an original, strictly parsed MIME field. This may
create additional simulated callback jobs for configurations that already
have callbacks enabled. It does not send external email.

Older raw captures are parsed when opened, so their readable repeated fields
appear in details. Their stored summaries and search indexes are not changed
automatically. The existing `messagepit reindex /path/to/messagepit.db` command
can rebuild those entries while the instance is stopped; reindex retains Bcc
recipients stored separately and does not create historical callback jobs. No
user database was reindexed during these checks. Invalid or ambiguous address
fields, repeated non-destination fields, all external mail clients and the
broader MIME contract remain unverified.

## Focused checks

Before the fix, `TestRepeatedRecipientHeadersInspection` missed second-field
recipients in details, search and local callback jobs. The companion
`TestSMTPRepeatedRecipientHeaders` incorrectly added visible or already blind
recipients from later fields to the first Bcc field in standalone, open and
local-account SMTP sessions. Both tests passed after the change.

The final focused race run also checked encoded display names, quoted local
parts, original MIME preservation, cross-environment searches, simulated
historical metadata and reindexing, strict callback proof, existing Bcc and
SMTP suppression behavior, and removal of all Bcc fields from a release to a
synthetic loopback receiver. The callback policy used only synthetic addresses;
no callback worker was started and no external mail destination was contacted.
These checks used local SQLite and do not constitute a full regression suite.

```sh
docker run --rm --pull=never --network none \
  -v "$PWD:/src:ro" -v "$PWD/../messagepit-go-mod:/go/pkg/mod:ro" \
  -v "$PWD/../messagepit-go-build:/root/.cache/go-build" \
  -e GOPROXY=off -w /src golang:1.25.14 \
  go test -race -count=1 -run '^(TestRepeatedRecipientHeadersInspection|TestSMTPRepeatedRecipientHeaders|TestSMTPRecipientIdentityCapture|TestCapturePreservesExistingAndEnvelopeOnlyBlindRecipients|TestQuotedCallbackValidation|TestQuotedCallbackProvedByStoredMIME|TestBlindRecipientMetadataFailureDoesNotEraseCapture|TestScopedSearchTreatsTextLiterally|TestScopedSMTPSuppressionEnvelopes|TestEmailCallbacksUseSMTPEnvelopeRecipients|TestReleaseRemovesAllBlindRecipientHeaders)$' ./internal/storage ./internal/smtpd ./server
```

The server test needs the existing compiled `server/ui/dist` files for Go's
embedded UI; no application image was rebuilt.
