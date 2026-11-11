# SQLite shared-era migration verification

Snapshot: 12 November 2026. Application source `fb9fdde5fadd8f4cc6790108e692868e1288064a` on `feature/platform-foundation`; Go 1.25.14 with `modernc.org/sqlite` v1.48.2. Tests used temporary synthetic databases only.

- **Initial FAIL:** two focused SQLite cases injected a failure inside migration `4.2.0` and while writing its version marker. In both cases, the old implementation left the `message_ownership` table behind even though the migration had not been recorded.
- **PASS:** the same cases passed after each SQLite migration from `4.0.0` onward and its version marker were placed in one transaction. On failure no tested table or marker remained, an unrelated synthetic record stayed intact, and retry succeeded after removing the injected fault.
- **PASS — local process restart:** a real locally built server created a synthetic local account, project, environment, service token and captured email. An injected `4.7.0` marker failure stopped the next startup without leaving its table or marker. After removing the fault, restart and migration retry preserved the account, project access, original capture and service credential; the old browser session was rejected and a fresh sign-in worked. Temporary processes and database were removed.
- **PASS:** fresh-schema and existing synthetic legacy migration tests passed, as did `go test -count=1 ./...`, `go vet ./...` and focused storage migration race tests.

This does not complete M2.1. The failure tests do not cover abrupt host loss, disk exhaustion, every historical schema or backup/restore. Migrations before `4.0.0` retain their historical behavior: one changes `PRAGMA foreign_keys`, which [SQLite documents as ineffective inside a transaction](https://www.sqlite.org/pragma.html#pragma_foreign_keys). The standalone rqlite path is unchanged and was not tested against a live rqlite service in this check. Future shared-era scripts must remain transaction-compatible.
