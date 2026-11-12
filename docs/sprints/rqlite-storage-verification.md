# Standalone rqlite email storage: local verification

Snapshot: 12 November 2026. Application source `43bcb1ddb1e2ed5920a7e78b8ee76a4855fe47af`; rqlite `10.6.4`, image `rqlite/rqlite@sha256:f9a1d17e4e0589c9ed9eee88f9cacb8eb45dc645bcd12051d00b1e6111035226`. Tests used synthetic data, isolated Docker networking and disposable rqlite storage.

- **Backend control — PASS:** a fresh single node became ready and an intentionally failing rqlite batch rolled back. The packaged `f2a280e` application also started and captured a synthetic SMTP email with this node.
- **Selected-delete failure and rerun:** on the `f2a280e` image, an injected error deleting message data returned HTTP 400 after the mailbox summary had already disappeared; the data row remained. Commit `feb0f07` submits selection, deletion and tag cleanup in one atomic batch. A later intermediate batch mishandled a trigger that made a tag invalid during mailbox deletion; the final batch detects that condition and rolls back. The packaged `43bcb1d` image retained both email rows after the injected error and removed both on retry.
- **Capture failure and rerun:** the packaged `feb0f07` image returned an SMTP error after an injected message-data failure but left a summary row without data. A real-database regression reproduced this for compressed and uncompressed messages. `43bcb1d` batches the summary and data writes. The packaged image returned the SMTP failure without leaving either row and stored both on retry, in both compression modes. A scoped capture on rqlite is rejected before any write.
- **Single-node regression — PASS:** nine selected-delete tests and capture tests, including both compression subtests, each passed three race-detector runs against the isolated node. They covered duplicate/missing IDs, concurrent deletes, rollback/retry, malformed sizes and tags, cleanup errors and tag changes during deletion. The runner verified its fixtures were created in rqlite and cleaned up after normal completion, SIGTERM and SIGINT. Its first local attempt could not execute the Go test binary because `/tmp` was mounted `noexec`; the test container was corrected and rerun.
- **Runner cleanup reporting — PASS:** a separate synthetic Docker-command harness reproduced a misleading `status: PASS` alongside `cleanup: FAIL` in the `43bcb1d` runner. The updated runner reports `FAIL` and exits nonzero when it cannot verify cleanup; SIGTERM and SIGINT cleanup checks also passed. This harness tests the runner's error reporting, not database behavior.
- **Three-node regression — PASS:** the same selected-delete and capture cases passed on a synthetic three-node cluster using the clean `43bcb1d` source. All three local replicas reached the expected fixture state. After the current leader container was killed, the remaining nodes elected another leader; the cases passed again and both surviving replicas converged. The first readiness checks failed because the local harness misread the version-2 `/nodes` response; the corrected rerun passed. All test containers and the internal network were removed.
- **Automated checks — PASS:** the full Go suite on `43bcb1d` recorded 730 passing test results, zero skips and zero failures. Go vet and focused SQLite/rqlite race tests passed. [Container evidence](container-smoke-43bcb1d.md) records the application image and the narrower Podman smoke.

The bundled `database/sql` rqlite driver still has no-op transaction methods. Only the email capture and selected-delete paths above use the server's atomic batch API; delete-all, search deletion, migrations and other transaction-dependent paths remain open. Shared local-account mode continues to reject rqlite. A lost response or leader change during a request can leave its outcome uncertain; retries, in-flight failure, other rqlite versions, TLS/authentication, recovery after restart, and multiple MIM DevLab processes were not established by these tests. rqlite documents [atomic batch transactions](https://rqlite.io/docs/api/api/) and SQLite documents the [`changes()` function](https://sqlite.org/lang_corefunc.html#changes) used by the selected-delete batch.

To repeat the single-node regression with existing local Go caches and a local tools image containing Go and Python:

```sh
docker pull rqlite/rqlite@sha256:f9a1d17e4e0589c9ed9eee88f9cacb8eb45dc645bcd12051d00b1e6111035226
python3 scripts/verify-rqlite-storage.py \
  --tools-image <local-go-tools-image> \
  --module-cache <go-module-cache-directory> \
  --build-cache <go-build-cache-directory>
```

The runner uses the pinned image, an isolated network namespace and temporary database storage. It mounts the source and module cache read-only, uses `GOPROXY=off`, and refuses to report success if tests are skipped or cleanup cannot be verified.
