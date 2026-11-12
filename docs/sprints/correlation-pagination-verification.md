# Correlation pagination: local verification

Snapshot: 12 November 2026. Application commit `a9d4a1fa7a5e79fcf821f357efba25f541463a1b` adds scoped ID-only cursor pages; `c6ea0bcfe7c852cfcca0df585e8d476b178a1e36` updates the capture-assertion helper. This is local evidence, not a real GitLab pipeline or complete absence-assertion guarantee.

- **Initial API FAIL and rerun:** a request for 25 records returned the legacy 100-record response because pagination was ignored. The updated API traversed 123 synthetic email, SMS and webhook IDs in one environment without duplicates or records from another environment. Requests without pagination retain the original up-to-100 response; explicit pages are limited to 100 IDs and use an opaque `next_cursor`.
- **Storage and authorization — PASS:** tests used tied timestamps across channels, deleted the prior page's final record, inserted a newer record between pages, reused a cursor with another environment, and rejected malformed cursors and limits. A local user and an environment-scoped viewer credential were checked against permitted and ungranted environments. A cursor is not a snapshot: additions and deletions during a traversal can change the visible set.
- **Initial helper FAIL and rerun:** the earlier helper missed an email older than 110 correlated SMS records. The updated helper found it and checked a count of 110. It rejects invalid cursors, duplicate pages, repeated cursors and incomplete scans; a positive assertion may pass from observed records, while unmet expectations fail when the scan is incomplete. Its per-poll scan is bounded to 1,000 IDs. An older server without pagination remains usable for short responses and satisfied positive expectations; a full legacy response is treated as incomplete.
- **Offline packaged workflow — FAIL and rerun:** using the original pagination fixture later recorded at `09752da` and the current helper, the preceding `a8a0104` image could not find the older email. The clean `c6ea0bc` Docker image passed the older-email and 110-SMS assertions, denied cross-environment access and removed captures and tokens. The client, helper and tools image shared only the network-disabled application's loopback namespace; test scripts were mounted separately. [Container evidence](container-smoke-c6ea0bc.md) records the image identities. The fixture was subsequently extended for the OTP check below.
- **Automated checks — PASS:** the Go suite ran 658 tests with no test skips in a network-disabled Go 1.25.14 image containing `jq`; focused correlation and helper race tests, Go vet, Bash syntax and ShellCheck passed. The assertion tests also passed on macOS with Bash 3.2 and the local `jq`. Earlier full-suite runs using the plain Go image did not have `jq`, so tests guarded by its presence were skipped in those runs; the new run includes them.

## Correlated OTP channel boundary

- **Initial FAIL and rerun:** the old lookup returned 409 for exactly 100 relevant SMS captures and for one relevant SMS surrounded by 110 unrelated webhooks. Commit `6e0de471bc611c29c37e7f4c76c689b48225f2c8` restricts the bounded query to the requested email or SMS channel. Exactly 100 relevant captures now work; more than 100 still return 409 without a code. Tests also cover an email code with 110 unrelated SMS messages, an older conflicting code at the 100-record boundary, cross-environment denial and a scoped CI viewer.
- **Offline packaged workflow — FAIL and rerun:** an extended synthetic drill on the previous `c6ea0bc` image returned 409 for one email code with 110 unrelated SMS captures. The clean `6e0de47` image returned the synthetic code, denied another environment and cleaned up, in addition to passing the paged assertions. [Updated container evidence](container-smoke-6e0de47.md) records the image identity.
- **PASS:** focused storage/API tests and race checks, Go vet, and the full Go suite of 659 tests with no test skips passed with the new lookup. The tests do not establish lookup performance on very large correlation sets or actual mobile notification delivery.

The earlier absence-check gap was addressed separately in `812d5cb`: [observation verification](correlation-observation-verification.md) records the initial failure, the bounded observation window and local reruns. The correlated OTP endpoint retains a conservative 100-record limit for the requested channel. Live rqlite, long-running workloads and a real GitLab job remain unverified.

The 100-record OTP bound described in this historical snapshot was subsequently removed; see [OTP pagination verification](correlated-otp-pagination-verification.md) for the new deadline and remaining limits.

The later [capture assertion streaming checks](capture-assertion-streaming-verification.md) replace the helper's 1,000-ID scan bound with time and memory budgets.

To repeat the isolated packaged workflow, provide a locally available application image and build the test-only tools image containing Python 3, Bash, curl and `jq`:

```sh
docker build -t mim-devlab-tools:go1.25-jq scripts/test-tools
python3 scripts/verify-correlation-pages.py --image <local-devlab-image> --tools-image mim-devlab-tools:go1.25-jq
```

The test-tools Dockerfile uses a mutable base tag and package repository; it is not a reproducible production-image recipe.
