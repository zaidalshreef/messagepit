# Scoped record authorization test after scheduled SMS

The full scoped-record authorization test uses a temporary SQLite view to pause content reads while access changes. After scheduled SMS columns were added, that view no longer exposed every column needed by SMS detail and simulation reads. The fixture now passes through `ScheduledAt`, `CanceledAt`, `ScheduledWork`, and `ScheduledWorkNext` while retaining the original body gate and assertions. No application query or authorization rule changed.

- **FAIL:** On integrated baseline `34009c37bfb4a44194fd7b50aa0e7081ab578f14`, the full `TestScopedRecordReadsRecheckAccess` reported 16 failures: authorized SMS detail and simulation reads returned HTTP 404, and their cancellation and sign-out checks ended before reaching the read gate.
- **PASS:** After adding those four columns to the test-only view, the same full test passed, including the existing authorization, revocation, cancellation and sign-out cases.
- **NOT VERIFIED:** The full server package and broader application regression were not run as part of this focused fix.

Both runs used the same command from the repository root:

```sh
docker run --rm --pull=never --network none -v "$PWD:/src:ro" -v "$PWD/../messagepit-go-mod:/go/pkg/mod:ro" -v "$PWD/../messagepit-go-build:/root/.cache/go-build" -e GOPROXY=off -w /src golang:1.25.14 go test ./server -run '^TestScopedRecordReadsRecheckAccess$' -count=1
```
