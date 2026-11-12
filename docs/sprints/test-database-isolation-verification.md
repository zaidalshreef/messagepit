# Go test database isolation

Date: 13 November 2026. Starting candidate: `0e7e8e2` plus this change.

The server, storage and POP3 test helpers previously read `MP_DATABASE`, the application's database setting, and then deleted captured messages. During local UI verification this cleared messages in an isolated synthetic browser fixture. The user's preview database was not mounted in that test container.

- **FAIL, then PASS:** The isolation verifier ran one existing test from each of the three packages with `MP_DATABASE` set to a valid synthetic SQLite sentinel. Before the change, all six default and explicit-test-database cases changed the sentinel. After the change, all six left it byte-for-byte unchanged; the explicit cases created and used their separate synthetic test databases.
- **PASS:** Seven server tests that select their own temporary database were rerun with an inherited synthetic `MP_TEST_DATABASE`. Each test ran, and the inherited database remained unchanged.
- **PASS:** The existing rqlite storage verifier used `MP_TEST_DATABASE` against its own network-isolated rqlite node. Its 15 selected parent tests and named subtests passed three race-enabled repetitions; database identity and container cleanup checks passed. The verifier recorded `0e7e8e2` plus the storage-helper and verifier changes; the later server-fixture updates were not part of that run.
- **PASS:** The full `go test ./... -count=1` suite and `go vet ./...` completed in separate network-isolated containers without an application database mounted.

The helpers now use temporary databases by default and accept `MP_TEST_DATABASE` as an explicit test-only override. That override remains destructive: it must point only to a disposable, isolated test database. The checks above cover the named helpers and tests, not every possible test or external database configuration.

The first attempted sentinel was an invalid SQLite file, causing the database initializer to retry repeatedly; that synthetic run was stopped and replaced with a valid SQLite sentinel.

To repeat the isolation check in an environment with Go and its dependencies available:

```sh
python3 scripts/verify-test-database-isolation.py
```
