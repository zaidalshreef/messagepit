# Local account lifecycle verification

Snapshot: 12 November 2026. Tested source: `9efebf6` on `feature/platform-foundation`. Tests used synthetic users and passwords, isolated local SQLite files and loopback listeners; temporary databases and server processes were removed or stopped afterward. These checks do not establish the full authorization, browser-protection or deployment matrices.

## Account behavior

- **PASS:** Real-SQLite tests exercise initial administrator bootstrap, existing-bootstrap preservation, invalid credentials, user creation, password change, administrator reset, disablement, grant removal and prevention of disabled-username reuse. Changes, resets, recovery and disablement invalidate previously issued local identities.
- **PASS:** The HTTP integration test exercises local sign-in, explicit project grants, password change, reset and disablement against real SQLite, including denial of old sessions and credentials. Separate session and browser tests cover sign-out.
- **PASS:** The offline recovery regression test covers a missing database, weak password, missing account, wrong tenant and a successful custom-tenant reset. It verifies that failures do not create a database or modify the schema, success invalidates the old identity, and a path containing URI-special characters targets the selected file.

## Recovery failure and rerun

On parent candidate `d43ad64`, an isolated command-line test returned an error for a mistyped tenant but nevertheless created that tenant's database tables. The new `TestOfflineAdministratorRecoveryDoesNotInitializeAnotherTenant` reproduced the same **FAIL** before the fix. The reset command now opens the existing SQLite file for read/write and updates the selected existing account without initializing a schema or running migrations.

On `9efebf6`, the same focused Go test **passed**. A separate macOS arm64 binary smoke with an actual stopped/restarted local server also **passed** the missing-file, weak-password, missing-account and wrong-tenant cases without new tables; a successful reset with a custom username and tenant rejected the old password and accepted the new one. The server log and command output were checked for the synthetic passwords. The command requires the operator to stop the server; it does not enforce that prerequisite itself.

The complete `go test -count=1 ./...` suite and `go vet ./...` passed in the Go 1.25.14 Docker toolchain after the change. The earlier PWA browser and Docker/Podman smokes were performed on `ead2ba8`; the account-recovery-only change was verified by the tests and local binary smoke described here.

## Still open

The broader session-origin, expiry, TLS/proxy and rate-limit matrix remains M1.2. M1.3 and later milestones own route-by-route permissions, long-lived connections and release readiness. Do not treat this account lifecycle verification as proof of those gates.
