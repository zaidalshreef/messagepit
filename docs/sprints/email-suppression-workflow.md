# Local email recipient suppression

15 November 2026. Project environments backed by SQLite have one manually managed recipient list. The Settings panel and the compatible single-object email API use the same list. A supported send with any listed To, Cc or Bcc address is rejected before it creates a capture or callback. This any-recipient rule is a local choice; the available reference material does not establish equivalent behavior for a partially suppressed ordinary message.

The list is environment-scoped, bounded to 10,000 addresses, and removed with its environment. A viewer can read it; a developer or administrator can change it. Domain comparisons ignore ASCII case while local-part case is preserved. A simulated bounce does not add an entry. Validation-only requests do not consult the list. SMTP, other email APIs, previously queued captures, and standalone/rqlite sends retain their existing behavior. Standalone suppression management is unavailable. No external email is delivered by this feature.

## Focused checks

- **PASS:** SQLite storage tests exercised open and local-account workspaces, isolation, duplicate and invalid addresses, quoted recipients, mixed batches, callbacks and capture notifications, capacity rollback, environment cleanup, missing envelopes, token revocation and retry after rollback. Selected existing capture, callback and migration checks passed.
- **PASS:** The compatible API tests exercised scoped list, filters, add and delete; single, batch and template sends; ordered failures; validation-only behavior; credential and input limits; and standalone behavior. These were local simulations, not live-provider or SDK tests.
- **PASS:** The generic management API and local email listener shared one list in an end-to-end HTTP test. The OpenAPI regeneration-input and served-document checks passed. An initial test failed because its synthetic request used a non-loopback address, and an existing single-object email-event YAML description was behind the served JSON; the loopback fixture and YAML were corrected before the same checks passed.
- **PASS:** The frontend build, focused ESLint and Prettier checks, and a disposable Chromium session passed. The browser added and removed an address, observed the simulated rejection and recovery, and checked the existing dark colors and 390-pixel width without screenshots. The first disposable server start rejected an empty SMTP bind; rerunning with a loopback-only bind succeeded.

Provider-wide parity, an actual rqlite fixture, other browsers, physical devices and release-wide regression remain unverified. The reference [suppression API](https://postmarkapp.com/developer/api/suppressions-api) informed the compatible request shapes; its real service was not contacted.
