# Email recipient identity

The local multipart and MIME email capture paths compare the parsed mailbox
local part exactly and compare ASCII domain letters without regard to case.
For example, `User@example.test` and `user@example.test` remain distinct,
while `User@EXAMPLE.test` is the same recipient as `User@example.test`.
Recipient-variable lookup, visible/blind classification and local callback
recipient deduplication use the same rule. Quoted local parts are compared after
Go's address parser decodes them; an `@` inside a quoted local part is not the
domain separator. The rule does not perform Unicode normalization, Unicode
domain folding or IDNA conversion. This is DevLab's local capture behavior;
matching details of external providers have not been verified.

The change preserves existing callback and scheduled-payload representations,
authorization checks, recipient limits, and local-only simulation. It does not
change the separate JSON email adapter's recipient validation or the SMTP
adapter's own recipient matching.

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

## Separate open limitation: quoted callback recipients

With a callback policy configured, a valid mailbox such as
`"User@tag"@example.test` is parsed to the unquoted `net/mail` address value
`User@tag@example.test`. The existing callback validator attempts to parse that
value again as raw address syntax and the request returns HTTP 500 with no
capture. This was reproduced in open and local modes; disabling the callback
policy allows the same capture. The fix in this file does not change the
validator or its persisted representation.

The desired acceptance test `TestQuotedLocalPartCallbackDesired` failed on the
unchanged baseline and failed again unchanged after this identity fix, both with
HTTP 500 and zero captures. Its evidence-only branch is
`codex/email-quoted-callback-repro-1114` at `715e61c775b3261133903d00c9e1be8e2088dd92`;
that branch intentionally contains a failing test and must not be integrated.
The next owner is the email callback queue: establish a lossless, validated
representation that supports parsed quoted local parts without accepting
malformed addresses, while preserving existing queued and scheduled payloads;
then rerun that same test plus old-payload, scope and recovery cases.

Reference: [RFC 5321 section 2.4](https://www.rfc-editor.org/rfc/rfc5321.html#section-2.4)
describes the potentially case-sensitive mailbox local part; the
[Go mail package](https://pkg.go.dev/net/mail) documents its parser and its lack
of Unicode normalization.
