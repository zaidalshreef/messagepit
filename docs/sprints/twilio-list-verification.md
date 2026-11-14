# Paged SMS list: local compatibility

Date: 14 November 2026. Owner: messaging. Starting candidate: `6861f1c`. The new collection read reuses the existing captured SMS data and the same simulated message shape as individual fetch. The [reference API](https://www.twilio.com/docs/messaging/api/message-resource#read-multiple-message-resources) describes account-scoped message listing and forward pagination. DevLab does not send carrier messages.

- **FAIL, then PASS:** The selected collection read did not exist. Focused SQLite checks now traverse tied timestamps in standalone, open and local-account workspaces without duplicates, exclude another account and environment, retain a stable continuation when a newer capture arrives, and apply sender/recipient filters. Responses are non-cacheable and labeled as simulations.
- **PASS:** Invalid, repeated, unsupported or scope-changed page parameters are rejected without returning a message body. A viewer in another environment cannot use the original environment's continuation. A 501-record page passes the ownership recheck. Media counts remain available without exposing the stored media URLs. Corrupt synthetic metadata fails without leaking its value; restoring it permits a successful retry.
- **PASS:** A database-side page budget split large captures into smaller forward pages while retaining correct offsets. Oversized individual captures, including Unicode and NUL-containing bodies and oversized stored metadata, returned HTTP 413 without exposing content. An initial attempt to inject an invalid direction failed at the database's direction constraint; the corrected synthetic corruption fixture used a different stored field. A paused read showed that token revocation, record reassignment, an account change and revocation with corrupt metadata prevent a response containing the captured body; this focused authorization check also passed with the Go race detector.
- **PASS:** The official Node SDK `twilio@6.3.0` used a disposable, network-isolated standalone runtime to create six synthetic messages and list them across multiple pages, filter by sender/recipient, separate accounts and reject unsupported date filtering and invalid credentials. The existing individual fetch check also passed after response formatting was shared. No external provider was contacted.
- **PASS:** A separate network-isolated standalone `rqlite/rqlite@sha256:f9a1d17e4e0589c9ed9eee88f9cacb8eb45dc645bcd12051d00b1e6111035226` node returned all three synthetic captures across pages before and after a storage reconnect. Scoped workspaces use SQLite; this does not establish clustered rqlite behavior.

The supported query parameters and operational limits are documented in the [SMS integration](../../README.md#sms-integration). Pages are not a snapshot and continuations are not authorization credentials. Ordering uses capture time, not a real sent timestamp; date filters, backward pagination, updates, deletion and other provider operations were not implemented in this list change. Later [deletion checks](twilio-delete-verification.md) cover one additional operation. Status and price fields are simulations/placeholders. The per-page storage budget bounds data returned by the database, not the final JSON size or aggregate concurrent resource use. Changes after the final authorization check cannot be recalled. Full regression, other SDKs, deployed applications and carrier behavior remain unverified.

To repeat only the SDK and rqlite checks with existing local images and dependencies:

```sh
scripts/verify-twilio-list-sdk.sh <sdk-prefix> <go-module-cache> <go-build-cache>
scripts/verify-twilio-list-rqlite.sh <go-module-cache> <go-build-cache>
```

The SDK prefix must contain `twilio@6.3.0`. Both verifiers create disposable, network-isolated containers and synthetic data; neither should point at an existing workspace.
