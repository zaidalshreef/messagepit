# Local stored-email discovery and retrieval

This workflow lets an application discover and read email captured through the multipart or MIME email API. It uses the existing inbox records and environment permissions; it does not contact an external provider or deliver email. The adapter follows selected fields from the provider's [events](https://documentation.mailgun.com/docs/mailgun/api-reference/send/mailgun/events/get-v3-domain_name-events) and [stored-message retrieval](https://documentation.mailgun.com/docs/mailgun/api-reference/send/mailgun/messages/get-v3-domains--domain-name--messages--storage-key-) references.

The inventory marks `GET /v3/{domain_name}/events` and `GET /v3/domains/{domain_name}/messages/{storage_key}` as partial. A separate [local copy workflow](stored-email-recapture-workflow.md) covers a bounded subset of the corresponding resend operation.

New captures retain their request domain and actual envelope recipients in the mailbox database and its backups, including blind recipients. Each retained capture has its own storage key, even when personalized captures share a MIME Message-ID. The inbox displays the capture ID and, where known, the source domain. Historic captures without trusted provenance are not inferred from message headers. Deleting a capture removes access to its key. Scheduled messages become discoverable when they are captured, not when they are queued.

On the email capture listener:

1. Send a supported multipart or MIME message using the existing credential and domain.
2. Request `GET /v3/{domain}/events?event=accepted`. Each returned local event identifies its recipient and includes `storage.key`. These events describe retained local captures, not a remote acceptance or delivery result.
3. Request `GET /v3/domains/{domain}/messages/{storage.key}` with an authorized credential for the same environment. The response contains supported parsed headers and bodies, and identifies itself as a simulation. The source domain and environment must match.

For example, using a local listener and an environment-scoped service credential already available as `DEVLAB_EMAIL_TOKEN`:

```sh
curl --user "api:$DEVLAB_EMAIL_TOKEN" \
  'http://127.0.0.1:8100/v3/example.test/events?event=accepted&limit=20'
curl --user "api:$DEVLAB_EMAIL_TOKEN" \
  "http://127.0.0.1:8100/v3/domains/example.test/messages/$CAPTURE_ID"
```

Set `CAPTURE_ID` to the `storage.key` from an event. Use the configured HTTPS listener when applicable. Several recipient events can point to the same stored capture.

The event list accepts `event=accepted`, `message-id`, `limit` from 1 to 300, and the local `cursor` parameter. The default limit is 100; unsupported, repeated or malformed filters return HTTP 400. If another page exists, the JSON response includes `DevLabNextCursor`; pass that value as `cursor` with the same filters. Results use stable capture-ID/recipient ordering rather than provider timestamp ordering, and pages are not a snapshot across separate requests. `paging` is empty and `storage.url` is omitted because the listener has no trusted public origin to put in a link. The local cursor is a DevLab extension; provider SDK pagination is not implied. Provider-specific stripping and signature extraction, remote retention behavior and other event types are not covered by this slice.

The stored-message response includes the actual envelope recipients and available parsed headers, plain text and HTML. It does not synthesize absent bodies or stripped content. A source domain must be a DNS-style ASCII name of at most 253 bytes; ASCII case is normalized and ownership is not verified. Bounded reads reject oversized source messages or decoded bodies rather than partially returning them.

Local accounts use a service credential with read access. Open workspaces use their existing environment selection header; standalone mode uses its configured email API key if one is set. The normal HTTP/HTTPS listener configuration applies. Responses use `Cache-Control: no-store`; access to the inbox and the provider adapter remains subject to the existing environment boundary.

## Verification and prior failures

- On the unchanged `d38bfecb` baseline, `go test ./internal/mailgun -run '^TestMailgunMIMECaptureAndRecovery$' -count=1` failed in standalone, open and local modes. The existing count expected four blind recipients but the documented [recipient identity rule](email-recipient-identity-verification.md) preserves the distinct uppercase local part, giving five. The fixture now checks the exact five addresses rather than only a count; the focused target passed with that corrected assertion. The original failure is not an unchanged-test pass.
- The first new discovery/detail fixture failed in all three modes because it assumed fixed header positions; generated Message-ID and Date headers can precede them. The fixture was corrected to select the repeated headers by name and verify their order, after which the same focused command passed.
- A valid compressed frame containing one byte less than the recorded decoded size initially returned HTTP 200 in standalone mode. The bounded reader now checks the decoded size before returning the message; the same focused corruption test rejects it and succeeds after the original data is restored.
- Focused storage race checks covered the new provenance, environment isolation, 1,000-recipient pagination, corrupt metadata, missing bodies and scheduled recovery after reopening SQLite. A synthetic component browser check covered optional source domains, copy feedback, Arabic/RTL and a narrow viewport. These checks do not establish rqlite or full browser/device coverage.
- Focused adapter race checks covered standalone, open and local-account modes, source isolation, invalid filters, repeated headers, in-flight credential or ownership changes, source deletion and recovery. The listener route was exercised separately by the SDK check; the `server` package compiled but had no matching test in that focused command.
- A pinned `mailgun.js` 8.2.2 client passed a source-mounted, network-isolated send, event-discovery and stored-read check for multipart, personalized and MIME messages, including domain isolation and missing credentials. The [reproducible verifier](../../scripts/verify-stored-email-sdk.sh) uses a disposable database and cached client dependencies. SDK pagination and a deployed application were not verified.
- A separate disposable open workspace captured a synthetic message; its event key matched the scoped inbox API and the ID and source domain shown in Chromium. The preview and its temporary database were removed after the check. Local-account browser integration and physical devices were not tested in this slice.
