# Bulk email deletion: local verification

Snapshot: 12 November 2026. Commits `ff97e3f`, `f33222c` and `1a2f44e` address the specific failures below. These checks use synthetic messages and local SQLite; they do not establish the full storage or upstream compatibility matrix.

- **Original transaction failures:** on `f327f82`, deleting a mix of existing, missing and duplicate IDs returned a SQL argument error. A separately injected database error also left the transaction open and the single SQLite connection unavailable to a subsequent bounded query.
- **Transaction rerun — PASS:** `ff97e3f` builds the deletion statement from the IDs actually found and rolls back on failure. Focused storage and real-HTTP tests verified unselected messages remain, a failed delete leaves records intact, the connection is released and a retry succeeds. The deletion counter changes only after the successful deletion.
- **Original invalid-request failure:** on `ff97e3f`, eight malformed or ambiguous request bodies each returned HTTP 200 and deleted both synthetic messages instead of returning HTTP 400. The documented empty-body, whitespace, empty-object and empty `IDs` array forms still deleted all messages.
- **Request rerun — PASS:** `f33222c` rejects malformed JSON, wrong types, unknown or duplicate fields, null requests/IDs and extra JSON values without deleting. The focused HTTP tests also verify case-insensitive `ids`, selected deletion with duplicate/missing IDs and the documented empty request forms. These changes deliberately reject unknown fields that older clients may have sent.
- **Packaged Docker rerun — PASS:** a synthetic client sent three messages over SMTP to an isolated `f33222c` container, then exercised invalid, selected and explicit empty HTTP deletes. The previous `4051958` image failed at the first invalid request. Both test containers were removed. [Image evidence](container-smoke-f33222c.md) records the source and runtime identities.
- **Null-entry failure and rerun:** a further test on `f33222c` sent a valid message ID followed by `null`. The request returned HTTP 200 and deleted the valid message. `1a2f44e` rejects null entries before any deletion; the same HTTP test passed. A separately repeated packaged drill failed on the `f33222c` image and passed on `1a2f44e`.
- **Automated checks — PASS:** the full Go suite on `1a2f44e` recorded 713 passing test results, zero skips and zero failures. Go vet and focused race tests for the HTTP and storage cases passed. The earlier full suite on `f33222c` recorded 712 passing test results with no skips.

An empty request remains an intentional instance-wide delete-all operation for compatibility, so clients should send a nonempty ID list when selecting records. In shared mode the legacy endpoint is restricted to system administrators. Bulk selection occurs before its transaction; concurrent captures or deletions and their metric totals still need dedicated verification. The other deletion paths, live rqlite behavior, crash/disk-full recovery and comparisons with a selected upstream Mailpit version remain open under M2.3, M3.5 and M7.1.

The focused cases can be repeated with:

```sh
go test -race -count=1 -run '^Test(BulkDelete|DeleteMessagesHandlesMissingAndDuplicateIDs|DeleteMessagesRollsBackAndReleasesDatabaseOnFailure)' ./server ./internal/storage
```
