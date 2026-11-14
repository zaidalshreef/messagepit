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

## Simulated sent-date filters

Starting candidate: `37992b4`. Exact, on-or-before and on-or-after UTC-day filters now use the same simulated send time as fetch and list responses. Incoming messages, queued captures and failures before a simulated send have no send time and do not match. ISO timestamps are interpreted as their UTC calendar day. Bounded scanning may return an empty page with a continuation; pages remain ordered by capture time and are not a snapshot. The configured delay can change a historical simulation, and an oversized scanned capture can still make a page return HTTP 413.

- **FAIL, then PASS:** date filters initially returned HTTP 400 in standalone, open and local-account workspaces. Focused checks now cover UTC day boundaries, Messaging Service timing, failure and inbound exclusions, exact and inclusive ranges, invalid parameters, environment/account isolation and filter-bound pagination. A separate test follows a continuation after a bounded scan returns no matches.
- **PASS:** a paused local-account read confirmed that moving a filtered-out capture to another environment blocks the response. Existing scoped list, budget and simulated-state checks also passed.
- **PASS:** the existing `twilio@6.3.0` client fixture created synthetic messages and exercised exact and range filters, pagination, invalid inputs and account isolation against a disposable network-isolated runtime. Full regression, other SDKs, clustered rqlite and deployed clients remain unverified.
