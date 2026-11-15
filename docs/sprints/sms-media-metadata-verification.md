# Local SMS media metadata

The local SMS client API exposes a bounded list and JSON detail for the ordered URLs already retained with a captured message. It derives stable synthetic `ME` IDs from the message ID and reference position; it does not create another media table or make a network request. `content_type` is null because bytes and MIME type were not inspected. Raw JSON includes a local `source_url` extension, which may contain signed query parameters and is visible only to an authorized message reader. For simulated incoming captures created after the declaration-storage upgrade, `declared_content_type` exposes the user's unverified declaration; `content_type` remains null. Older captures and outgoing references have no declaration. The selected Node SDK discards unknown fields, so the original reference remains available through raw JSON and the existing inbox. Dates describe local capture time. The [reference media resource](https://www.twilio.com/docs/messaging/api/media-resource) also offers binary content and individual deletion; those operations are not simulated here. A binary read returns 501 without redirect, and deleting the parent makes its metadata unavailable.

The list accepts `Page` and `PageSize`, with default 50 and maximum 1,000; the underlying capture contains at most ten URLs. Continuations are relative to the local route. A later date-filter follow-up is documented below; page tokens, XML and individual media deletion remain unsupported. IDs remain stable across a reconnect while the parent and its ordered references are unchanged. A client must not treat a local ID, null content type, captured URL or timestamp as evidence of real media retrieval or delivery.

- **FAIL, then PASS:** The official Node SDK `twilio@6.3.0` initially received HTTP 404 when listing media of a locally captured message. In a disposable network-isolated runtime, the rerun traversed one-item pages forward and backward, fetched each item, verified null content type and local IDs, and confirmed 501 without redirect for binary content and 404 after deleting the parent. SDK transport rejected unexpected origins and rewrote only the expected API paths to loopback.
- **PASS:** Standalone with and without a token, open workspace and local-account tests cover account/environment isolation, invalid credentials, empty lists, repeated references, paging limits, unsupported parameters, signed-reference privacy in errors and logs, no outgoing request to a local source, database corruption and repair, reconnect stability and deletion cleanup.
- **FAIL, then PASS:** A paused media read initially returned metadata after the parent account changed. The existing account-and-ownership recheck is now reused after the read, followed by a credential/environment recheck. Focused race checks cover in-flight account changes, revocation, ownership moves, deletion, revoked access with corrupt data and successful recovery. Existing fetch/list authorization fixtures initially failed to reach their gates because their views omitted scheduled-SMS columns; restoring those columns made the original tests pass.
- **PASS:** A separate isolated single-node rqlite fixture exercised list/detail, stable ID after reconnect and parent deletion. Clustered rqlite, other SDKs, real media services and deployed applications remain unverified.

The declaration-storage follow-up first reproduced loss after callback completion and database reopen, then passed the same check. Focused race-enabled checks cover ordered declarations, signed retries, SQLite migration rollback/retry, pending pre-upgrade callbacks, malformed or misaligned stored values, local/open authorization, in-flight revocation, metadata cleanup and recovery. An isolated rqlite 10.6.4 fixture passed migration rollback/retry and standalone capture/reconnect; scoped incoming simulation remains unavailable on rqlite. The first provider reconnect test returned `sql: no rows` because its fixture used temporary storage; setting an explicit test database path fixed the fixture and the same test passed. Frontend lint and build passed; this follow-up did not run a browser check or test a carrier or deployed application.

After integration with the localized cleanup settings, the combined frontend build passed using the existing dependency cache. The earlier focused checks remain the evidence for their respective isolated candidates.


## Date-filter follow-up

The local media list accepts `DateCreated`, `DateCreated<` and `DateCreated>` using the [media-list reference](https://www.twilio.com/docs/messaging/api/media-resource). An exact date selects its UTC day; the `<` and `>` query keys select on or before, and on or after, UTC midnight respectively. An exact-key value may alternatively begin with `<=` or `>=`. RFC 3339 input is reduced to its UTC date. Combined filters intersect; duplicate, empty, malformed and unsupported parameters return HTTP 400. First, next and previous page links retain the filters. All media references attached to one local capture share its timestamp; no individual remote media time is inferred.

- **FAIL, then PASS:** a valid date query originally returned HTTP 400. Race-enabled Go reruns cover matching and empty results, exact midnight and the following millisecond, UTC offsets, combined and disjoint filters, filtered pagination, invalid input, account and environment isolation, corrupt stored data and recovery in standalone, open and local-account modes. Filtered media reads also passed the in-flight account, credential, ownership and deletion checks; existing message-date filtering regressions passed. The first test version inadvertently called `FailNow` on a parent test; the corrected initial case still reproduced the 400 response.
- **PASS:** Twilio Node SDK 6.3.0 with a fake, network-free transport produced the `DateCreated`, `DateCreated<` and `DateCreated>` forms accepted by the handler; this checks parameter serialization only, not an SDK-to-application HTTP flow.
- **Limits:** the reference describes filtering relative to midnight but uses inconsistent example parameter names. The above rules are explicitly local behavior; live-provider edge semantics, other SDKs, multi-node storage, real media retrieval and carrier delivery remain unverified.


## Date-filter input bounds follow-up

The shared SMS message and media date-filter parser limits each decoded value to
64 bytes, including an optional comparison prefix, before parsing or constructing
pagination links and cursors. Date-only values and typical RFC 3339 fractional
seconds and timezone offsets remain supported. Longer valid fractional values
are rejected with HTTP 400 without returning the supplied value.

- **FAIL, then PASS:** an RFC 3339 value with 100,000 fractional digits returned
  HTTP 200 and produced approximately 301 KiB of repeated pagination links on
  each endpoint in standalone, open and local-account fixtures. Focused reruns
  reject oversized exact, before and after filters and both comparison prefixes,
  while preserving ordinary timestamps and the 64-byte boundary.
- **FAIL, then PASS:** `+24:00` was accepted as an RFC 3339 offset on both
  endpoints in all three modes because Go's time parser accepts some out-of-range
  offsets. Hours of 24 or minutes of 60 are now rejected; focused checks cover
  both signs, exact and inequality filters, and valid offsets and fractions.
