# Email recipient identity

The local multipart, MIME, and JSON email capture paths compare the parsed
mailbox local part exactly and compare ASCII domain letters without regard to
case.
For example, `User@example.test` and `user@example.test` remain distinct,
while `User@EXAMPLE.test` is the same recipient as `User@example.test`.
Recipient-variable lookup, visible/blind classification and local callback
recipient deduplication use the same rule. Quoted local parts are compared after
Go's address parser decodes them; an `@` inside a quoted local part is not the
domain separator. The rule does not perform Unicode normalization, Unicode
domain folding or IDNA conversion. This is DevLab's local capture behavior;
matching details of external providers have not been verified.

The changes preserve existing valid scheduled payloads, authorization checks,
recipient limits, and local-only simulation. The SMTP adapter's ordinary
envelope-to-header comparison uses the same identity rule as described below.

## Focused checks

Before the change, `TestMailboxIdentityBlindRecipients` lost case-distinct blind
recipients in standalone, open and local modes for both multipart and MIME.
`TestMailboxIdentityPersonalizedRecipients` rejected valid case-distinct
recipient-variable maps in those modes. `TestMailboxIdentityCallbackRecipients`
and `TestMailboxIdentityScheduledCallbackRecovery` collapsed case-distinct
callbacks. The following command failed with those cases before the fix and
passed unchanged after it:

```sh
docker run --rm --pull=never --network none \
  -v "$PWD:/src:ro" -v "$PWD/../messagepit-go-mod:/go/pkg/mod:ro" \
  -v "$PWD/../messagepit-go-build:/root/.cache/go-build" \
  -e GOPROXY=off -w /src golang:1.25.14 \
  go test ./internal/mailgun ./internal/storage -run '^TestMailboxIdentity' -count=1
```

The final focused checks also cover domain-case duplicates, Unicode and quoted
local parts, scope denial, personalized variables, immediate simulated callback
jobs, scheduled capture and failed scheduled callback insertion followed by a
successful retry. Existing focused tests for legacy scheduled payloads,
callback rollback, queue capacity and recipient-variable recovery passed.
The callback targets in these tests are synthetic; no event was sent to a real
provider. A full regression suite was not run.

## JSON email client recipient comparison

Recipient uniqueness inside one personalization, Reply-To uniqueness, and the
per-request blind-copy setting use the same parsed-mailbox rule. Existing
clients that previously received a duplicate error for case-distinct local
parts can now capture both. Repeated local parts with only ASCII domain-case
changes remain duplicates; separate personalizations remain independent.
Quoted local parts keep their valid addr-spec when the blind-copy setting is
added. JSON field-name duplicate detection retains its separate Unicode folding
rules and application-defined keys keep their existing treatment.

Before this change, `TestSendGridDistinctRecipientIdentity`,
`TestSendGridDistinctReplyIdentity`, and `TestSendGridDistinctGlobalBCCIdentity`
all failed in standalone, open and local modes with duplicate errors. The same
focused tests passed after the correction; later additions also checked
validation-only requests and simulated callbacks. Domain-case duplicate,
recipient-limit, scoped authorization, scheduled queue rollback/recovery,
Reply-To substitution and JSON-field duplicate checks passed. Old tests that
expected whole-address Unicode folding were updated to use true same-local-part,
domain-case duplicates; they do not establish external provider equivalence.

The upstream [personalization documentation](https://www.twilio.com/docs/sendgrid/for-developers/sending-email/personalizations)
requires recipient uniqueness but does not specify the Unicode/local-part
comparison used here. This is a local identity rule, not a claim about a real
provider's matching behavior or delivery.

## Quoted callback recipients

Previously, with a callback policy enabled, `"User@tag"@example.test` was
stored by the address parser as the decoded value `User@tag@example.test`.
Reparsing that value as address syntax failed, and a valid local capture
returned HTTP 500. The original `TestQuotedLocalPartCallbackDesired` failed on
the baseline with zero captures and passed unchanged after this correction.

New multipart, MIME, JSON-email and SMTP captures retain canonical addr-spec
syntax for explicit callback recipients. A quoted mailbox is emitted with the
necessary quotes; ordinary addresses keep their existing form. When a capture
uses MIME header metadata instead of explicit envelope recipients, a decoded
address requiring quotes is accepted only if the original raw MIME header
strictly parses to that exact mailbox. Explicit stored strings still require
valid canonical address syntax; malformed unquoted strings, display names,
header injection and unproved decoded values remain rejected.

There is no schema migration. Old, valid scheduled callback recipients remain
readable, and old captures without an envelope do not invent recipients. An
old scheduled explicit value such as `User@tag@example.test` is ambiguous and
continues to fail closed; it remains queued for inspection rather than being
silently guessed. If a deployment is rolled back to an older binary, newly
queued quoted addr-specs may again fail on release. The platform does not
provide a migration or automatic repair for ambiguous legacy entries.

Focused tests cover the original acceptance case, multipart/MIME paths in three
modes, scoped JSON-email and SMTP envelope callbacks, strict input validation,
raw MIME evidence, old payloads, and failed scheduled callback insertion with
retry. Events are locally simulated; no provider delivery was tested.

## Case-distinct callback follow-up

The focused `TestCaseDistinctRecipientCallbacks` passes in open and local
workspace modes. It checks that two synthetic recipients whose local parts
differ in case, including Unicode characters, remain distinct both in the
captured message and in each queued callback event. The check covers the local
adapter and callback records; it does not establish external provider behavior
or delivery. The broader regression suite was not rerun for this follow-up.

## SMTP envelope reconciliation

Ordinary SMTP captures now compare parsed envelope and header mailboxes with
the shared identity rule. A case-distinct envelope recipient absent from the
headers is retained in the captured Bcc field; ASCII domain-case differences
do not invent a blind recipient, and an address quoted in the visible headers
is not added to Bcc merely because its parsed local part contains `@`.
Existing Bcc values and header-only visible addresses remain present. This
identity correction did not change repeated-recipient or repeated-header
handling; the later [repeated-header follow-up](email-repeated-recipient-headers-verification.md)
extends selected repeated fields. Neither establishes external provider
delivery behavior.

Before the correction, `TestSMTPRecipientIdentityCapture` failed over real
local SMTP connections in standalone, open and local-account modes. It showed
missing case-distinct blind recipients and spurious quoted visible recipients
in both raw and inspected messages. After the correction, the focused race run
below passed, including existing Bcc, SMTP callback, scoped authorization and
scheduled-capture checks. The first combined run also exposed an outdated Bcc
test fixture: it attempted a scoped capture while both workspace modes were
disabled, so the suppression guard correctly rejected it. The fixture was
updated to enable open workspace mode for that scoped case, and the same run
passed. Synthetic addresses and local SQLite were used; no external email was
sent and a full regression suite was not run.

```sh
docker run --rm --pull=never --network none \
  -v "$PWD:/src:ro" -v "$PWD/../messagepit-go-mod:/go/pkg/mod:ro" \
  -v "$PWD/../messagepit-go-build:/root/.cache/go-build" \
  -e GOPROXY=off -w /src golang:1.25.14 \
  go test -race -count=1 -run '^(TestSMTPRecipientIdentityCapture|TestCapturePreservesExistingAndEnvelopeOnlyBlindRecipients|TestEmailCallbacksUseSMTPEnvelopeRecipients|TestQuotedCallbackEnvelope|TestScopedSMTPAuthenticationAndRevocation|TestSMTPScheduledCaptureModes)$' ./internal/smtpd
```

## Quoted spaces in SMTP envelopes

The SMTP listener accepts selected quoted local parts containing spaces, such
as `"User Name"@example.test`, in MAIL and RCPT paths. The normal address
parser still validates the mailbox; spaces outside the quoted local part,
controls and comments after the domain are rejected for these paths. The later
[angle-bracket follow-up](#quoted-angle-brackets-in-smtp-envelopes) extends
the extractor. This does not establish complete SMTP mailbox syntax or
external delivery. [RFC 5321 section 4.1.2](https://www.rfc-editor.org/rfc/rfc5321.html#section-4.1.2)
permits spaces inside a quoted local part.

An initial test run failed to compile because of a test-only formatting error;
after that was fixed, `TestSMTPQuotedSpacesCapture` reproduced a `553` failure
for a valid sender in standalone, open and local-account modes. The focused
race run below passed after the listener change. It covers valid and invalid
envelopes, escaped quotes, the captured sender and blind recipients, local
callback jobs, environment isolation and SMTP scheduling acceptance. A
separate existing scheduled-callback test in the same run uses a quoted local
part with a space and `@` and verifies database failure, rollback and recovery.
No callback worker or external provider was contacted; the SMTP scheduling
check establishes queue acceptance, while the storage test establishes its
quoted-recipient callback recovery. A full regression suite was not run.

```sh
docker run --rm --pull=never --network none \
  -v "$PWD:/src:ro" -v "$PWD/../messagepit-go-mod:/go/pkg/mod:ro" \
  -v "$PWD/../messagepit-go-build:/root/.cache/go-build" \
  -e GOPROXY=off -w /src golang:1.25.14 \
  go test -race -count=1 -run '^(TestSMTPQuotedSpacesCapture|TestSMTPRecipientIdentityCapture|TestSMTPRepeatedRecipientHeaders|TestSMTPEnvelopeKeywordsAtStart|TestSMTPEnvelopeKeywordsCaptureModes|TestQuotedCallbackValidation|TestQuotedCallbackScheduledRecovery)$' ./internal/smtpd ./internal/storage
```

## Quoted angle brackets in SMTP envelopes

The path extractor now distinguishes the outer SMTP path brackets from literal
angle brackets inside a quoted mailbox, including quoted values with spaces,
an `@` and escaped quotes. The existing address parser still validates the
whole mailbox. Unquoted or unbalanced brackets are not accepted as extra path
content. Before the change, the expanded `TestSMTPQuotedSpacesCapture` failed
with `501` for a valid quoted sender in each of the three local modes. The
focused race run below passed after the change, including ordinary MAIL/RCPT,
invalid syntax and retry, SIZE and command limits, environment isolation,
inspected recipients, callback jobs and scheduled SMTP acceptance. Callback
and queue checks use synthetic data; no external delivery was performed.

```sh
docker run --rm --pull=never --network none \
  -v "$PWD:/src:ro" -v "$PWD/../messagepit-go-mod:/go/pkg/mod:ro" \
  -v "$PWD/../messagepit-go-build:/root/.cache/go-build" \
  -e GOPROXY=off -w /src golang:1.25.14 \
  go test -race -count=1 -run '^(TestSMTPQuotedSpacesCapture|TestSMTPRecipientIdentityCapture|TestSMTPRepeatedRecipientHeaders|TestSMTPEnvelopeKeywordsAtStart|TestSMTPEnvelopeKeywordsCaptureModes|TestCmdMAIL|TestCmdMAILBeforeEHLO|TestCmdMAILAfterRCPT|TestCmdRCPT|TestSMTPSessionRecipientLimit|TestSMTPSizeDeclarationProtocol|TestOversizedCommandAndAuthenticationLinesCloseConnection|TestEmailCallbacksUseSMTPEnvelopeRecipients|TestQuotedCallbackValidation|TestQuotedCallbackScheduledRecovery)$' ./internal/smtpd ./internal/storage
```

## Personalized and scheduled SMTP recipients

Expanded SMTP recipient lists, recipient-variable captures, private Cc checks
and blind-copy deduplication now use the same parsed-mailbox identity as the
other local email paths. Local-part case is preserved, while ASCII domain case
is ignored. Thus `User@example.test` and `user@example.test` can receive
different personalized captures, but `User@EXAMPLE.test` duplicates the first
address. The existing privacy rule still rejects a Cc that matches a selected
private recipient and removes selected recipients from blind-copy metadata.

Before the correction, focused tests returned `550` for case-distinct
personalized lists, a case-distinct Cc and recipient-variable batches. The
focused race run below passed after the correction in standalone, open and
local-account fixtures. It covers case-distinct Unicode and quoted recipients,
one capture and simulated callback per recipient, raw-message privacy,
domain-case duplicates, Bcc metadata, environment isolation, and mixed
immediate and scheduled recipients. Existing ordinary SMTP, substitution,
recipient-variable and suppression checks also passed. The new expansion
cases call the capture handler directly; the run includes an existing
local-socket check for ordinary SMTP identity. No callback worker or external
provider was contacted, and no full regression suite was run.

The check ran in the already-running, source-mounted development container
using its existing Go and dependency caches. The application preview and its
database were not restarted or used for test data.

```sh
go test -race -count=1 -run '^(TestSMTPExpandedMailboxIdentity|TestSMTPExpandedCopyIdentityAndScheduling|TestSMTPRecipientVariablesMailboxIdentity|TestSMTPAPIHeaderRejectsInvalidRoutingAndScheduling|TestSMTPAPIExpandedHeadersRejectPrivateCopies|TestSMTPAPIEnvelopeRecipientsAndPolicies|TestSMTPAPISubstitutionsPreserveMIMEAndPrivacy|TestSMTPRecipientVariablesCapture|TestSMTPRecipientVariablesRejectInvalidBeforeCapture|TestSMTPRecipientIdentityCapture|TestScopedSMTPSuppressionEnvelopes)$' ./internal/smtpd
```

Reference: [RFC 5321 section 2.4](https://www.rfc-editor.org/rfc/rfc5321.html#section-2.4)
describes the potentially case-sensitive mailbox local part; the
[Go mail package](https://pkg.go.dev/net/mail) documents its parser and its lack
of Unicode normalization.
