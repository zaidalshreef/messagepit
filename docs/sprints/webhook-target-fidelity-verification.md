# Webhook target fidelity and literal body search

New listener captures record the received authority and Go's parsed escaped path separately from the existing decoded path, query and captured headers. The decoded path still selects mocks. Older rows retain empty target fields; their original authority and escape choices are unknowable. The observed authority and escaped path do not select replay destinations.

Focused checks use temporary SQLite databases and a real loopback listener. Standalone, open and local-account captures preserve an authority with a port, an encoded slash, the decoded route, query and binary body. The open-workspace mock still matches the decoded path. Scoped searches exercise the two new target fields and literal ASCII, wildcard characters and Arabic after a NUL byte, and do not return another environment's capture. The existing standalone wildcard search contract is retained.

The scoped replay check verifies that the detail endpoint returns the recorded fields only in the authorized environment and that replay sends to its separately approved receiver, with the original binary body and without captured credential headers. The recorded authority does not become the outgoing Host header. SQLite migration tests exercise unprefixed and tenant-prefixed databases, a rejected schema marker, rollback, successful retry, idempotence and preservation of an older capture without invented metadata.

Focused verification in the existing source-mounted development container used temporary databases and `go test -race` with offline Go dependencies. `TestWebhookTargetMigrationRollbackAndRetry`, `TestWebhookTargetFidelityFromListener`, `TestScopedSearchTreatsTextLiterally` and `TestStandaloneSearchPreservesWildcardBehavior` passed. Existing webhook listener, scope, CORS, credential-redaction and incomplete-body recovery tests passed. The UI build and targeted ESLint and Prettier checks passed.

An initial combined run **failed** in two existing server access tests: their synthetic SMS views were missing columns required by the current SMS reader, causing HTTP 404 in the SMS scenarios. The scoped-record fixture was updated to include the missing columns. A race-enabled rerun of the same `TestScopedRecordReadsRecheckAccess` test **passed**, along with `TestScopedWebhookReplay`, `TestScopedOpenAPIRegenerationInput` and `TestOpenAPIDocumentsScopedWorkflows`. The AI-specific test also failed in that initial run for its SMS fixture and was initially deferred. The SMS columns were subsequently added to that test-only view; a race-enabled rerun of `TestAIRechecksAccessBeforeSendingCapture` **passed** using its synthetic local provider. This is a regression check for the capture schema, not an evaluation of AI workflows or a real model.

Scope and limitations:

- The escaped path is Go's parsed `EscapedPath`, not a guarantee of preserving every raw request-target byte or request form.
- SQLite's case folding here is ASCII-only. A search query containing NUL and general binary-sequence search are not supported. This change has not been load-tested for large bodies.
- rqlite may encode bodies as text for transport; this increment does not guarantee search over their decoded bytes. Its migration uses the existing atomic batch mechanism, but has not been verified against a live rqlite node.
- The interface changes have been built and checked statically; a browser and device matrix has not been run for this increment. These focused checks do not by themselves close the broader M4.3 release gate.
