# Prometheus values: local verification

Snapshot: 12 November 2026. Application source `405195872452b7dd42d2adb02fae686f04fe91ff` corrects process counters, initial uptime and concurrent reads. Test-only commit `e3cb4fc` adds a real-timer container drill. This is local evidence for the cases below, not complete observability acceptance.

- **Initial failures:** on `9fece8b`, an idle refresh added all five cumulative counters again; after a second event the counters reported four events instead of two. Before the HTTP listener started tracking time, uptime reported approximately 9.2 billion seconds. A race-detector test reported six races involving uptime, SMTP counters and the deleted-email counter. After the first fix, a focused test also showed scoped email deletion and retention did not increment the deletion counter.
- **Focused rerun — PASS:** a real loopback SMTP client captured two synthetic emails and the Prometheus HTTP handler returned the matching event and byte totals. Repeated and concurrent idle refreshes did not increase totals; concurrent new events were counted once. Scoped email deletion and retention incremented the email counter, SMS deletion did not, and a fault injected after an email deletion caused the retention transaction to roll back without incrementing the count. Concurrent runtime-stat reads and writes passed the race detector.
- **Real-timer container rerun — PASS:** using the separately mounted `e3cb4fc` fixture, the preceding `e7770ea` image failed with implausible initial uptime and counters rising during an idle 15-second refresh. The clean `4051958` image reported correct values through two synthetic SMTP captures and an intervening idle refresh; the captured byte totals matched the stored message sizes. The same internal-network drill passed shared metrics isolation and standalone compatibility. Its normal cleanup and the existing SIGTERM/SIGINT cleanup checks passed; interruption specifically during the timed value test was not exercised.
- **Automated checks — PASS:** the full Go suite produced 693 passing test results with no skips or failures, using Go 1.25.14 and `jq`; Go vet and focused race tests for metrics, runtime statistics and retention passed. [Container evidence](container-smoke-4051958.md) records the tested Docker and Podman image identities.

Metric names and counter types are retained. SMTP counters describe the SMTP listener; the deleted-message counter covers email, not SMS or webhooks. Values are process-local, reset on restart and refresh every 15 seconds; separate metrics are not an atomic cross-field snapshot and do not identify individual projects. Later [deletion tests](bulk-deletion-verification.md) cover pairs of selected, delete-all and search SQLite requests; mixed operations, live rqlite, metric cardinality/privacy, production monitoring and broader failure scenarios remain open under M7.1 and the relevant storage tasks.

Repeat the local container test with locally available images:

```sh
python3 scripts/verify-prometheus-boundary.py --image <local-devlab-image> --tools-image <local-python-image> --verify-values
```
