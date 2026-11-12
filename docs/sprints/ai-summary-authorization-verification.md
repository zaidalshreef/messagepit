# AI summary authorization: local verification

Snapshot: 12 November 2026. Application commit `a8a010453e489a080877969bda2525653efc2d22` rechecks access after a model request. This is focused synthetic evidence, not completion of the AI security matrix or acceptance of a provider.

- **Initial FAIL and rerun:** a loopback model provider revoked a user's project role or deleted the selected record while the request was in flight. The old handler returned the synthetic summary in both cases; the updated handler returns not found. The first test-fixture run failed earlier because the local user had not been created; the corrected fixture reproduced the actual authorization failures.
- **Further FAIL and rerun:** after the first project/record fix, resetting the local user's password or revoking an authenticated service token during the request still returned the summary. Both now return not found. Disabling the account also returns not found; disabling already removed its project grants. A positive case confirms an active service token can still obtain a summary.
- **Local session — FAIL and rerun:** an actual local sign-in and sign-out through the session middleware initially left the provider request running. The updated handler links the provider request to the session lifetime and does not return the summary after sign-out. An intermediate fixture did not observe the connection closing because it had not consumed the request body; consuming it made the connection-cancellation check reliable.
- **Shared recheck — PASS:** the AI handler rechecks the local identity or service token, then project permission and record ownership. The same identity recheck is reused by the existing live-event authorization path; focused live-event tests passed. These checks fail closed on a failed credential lookup.
- **Automated checks — PASS:** focused AI and live-event tests, the focused race run, the full `go test -count=1 ./...` suite and `go vet ./...` passed in network-disabled Go containers with loopback-only fixtures.
- **Offline application drill — FAIL and rerun:** an isolated application image captured a synthetic SMTP message and sent it to a synthetic loopback provider. An active scoped token received the expected summary. The provider then revoked that token while processing another request. On image `82063aa`, the request incorrectly returned HTTP 200; on the clean `a8a0104` image, it returned HTTP 404, later token reuse returned HTTP 401, and the capture was removed. An earlier fixture run returned HTTP 401 because it assembled the already-complete token incorrectly; that client error was corrected before the old-image failure was reproduced. The client and provider shared only the network-disabled application's loopback namespace, and the test script was mounted separately from the image.

Repeat the offline drill with locally available DevLab and tools images:

```sh
python3 scripts/verify-ai-revocation.py --image <local-devlab-image>
```

A model provider receives the selected content before it can produce a response. Revocation or deletion cannot retract data already delivered, and cancellation is best effort. There is a small interval between the final checks and writing the response; this is not a transactional guarantee. Account/password and service-token changes are rechecked when the provider returns; unlike session sign-out, they do not actively cancel a request already in flight.

**Open — AI/security owner:** complete selected-field and attachment exclusion tests across all supported capture types, provider error/no-egress and disabled-AI behavior, hostile prompts and untrusted output handling, explicit disclosure, rate/concurrency bounds and deployment privacy review. Model quality, live-provider behavior and the rest of the [AI capability plan](ai-platform-plan.md) are not established by this test.
