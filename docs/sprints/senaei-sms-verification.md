# Observed Senaei SMS adapter: local verification

Snapshot: 12 November 2026. This verifies the documented client subset on application source `bb8f5b25df484a6f9324dc9b537bc3cec66e4c04`; it is not acceptance of a deployed application or the complete OurSMS API. See the [adapter contract](senaei-sms-adapter-contract.md) and [application integration review](external-app-integrations.md).

The isolated Laravel-client drill was repeated successfully on the image built from `97d7a5eef2e88f6ccd2fc4f89e28d64a95b7e3fe`; [updated container evidence](container-smoke-97d7a5e.md) identifies that image. The application source and local-dependency limits below still apply.

## Source and environment

- The copied Senaei SMS service, its interface and helper file came from local commit `c7e3d6cd3741bc7cd7325f23b5f33154d0dea8d5`; the SMS service blob `46fd1d3ae80981b15a28a2570ab2dc8750d29206` also matches the cached remote QA ref. Neither ref proves the current remote branch.
- The drill mounted the local application's existing `vendor` directory read-only and used PHP image configuration `sha256:0ba0a5a88f5a6c88094114810047c046249938048890ed4af8a4ef355798d092` (PHP 8.4.27). The locally installed Laravel framework matched QA lock version `v11.45.1`; a metadata comparison found 11 missing and 11 different versions among 217 production packages. For example, local Guzzle was `7.15.3`, while the QA lock specified `7.9.3`. This is not an exact QA dependency or runtime reproduction. OpenTelemetry auto-instrumentation warned that its PHP extension was unavailable; instrumentation was not tested.
- The application image, source receipt and independent Docker/Podman smoke identities are in [container evidence](container-smoke-bb8f5b2.md). The test used an internal Docker network, synthetic credentials and content, an ephemeral database, and a synthetic certificate. The app and test controller shared a network namespace for local sign-in; a TLS proxy in that namespace connected to the adapter over loopback. The Laravel HTTP client verified the certificate and hostname. No real application configuration, environment file or live system was used.
- The actual selected application files and local dependencies were read-only; the tracked-worktree status hash was unchanged after the drill. The source branch was not checked out, reset or altered. Test records were deleted and containers, network and temporary files were removed.

## Results

- **PASS — Atomic capture:** an injected failure on the second insert rolled back the full two-recipient batch and emitted no pre-commit events. A retry stored both records with the expected scope and correlations. An earlier per-record implementation **failed** by retaining the first record; the transactional implementation passed the same focused test and race check.
- **PASS — Handler contract:** focused real-SQLite tests cover success, malformed/trailing JSON, unsupported content types, invalid fields and Unicode controls, a 1 MiB request limit, 100-destination limit, invalid correlation, invalid/viewer/revoked/expired credentials, insecure remote transport, separate environment ownership, injected storage failure and retry, cleanup and disabled shared authentication. Initial tests **failed** on the unimplemented stub and on accepted control characters; both passed after implementation and validation fixes.
- **PASS — Observed Laravel client:** the selected service captured two recipients through verified HTTPS; invalid and viewer credentials, an untrusted certificate and a revoked token failed. A second environment received only its own message. A proxy explicitly recorded one injected HTTP 503 before capture, after which the client's configured retry produced exactly one successful batch. Synthetic records were removed and selected verbose application logs contained none of the synthetic credentials, recipients or message content.
- **PASS — Source checks:** `go test -count=1 ./...`, `go vet ./...` and focused race tests passed locally. The isolated Docker client drill was rerun using the repository script below.

The first Docker drill **failed** because Docker Desktop did not publish the UI port from an internal-only network. A second readiness attempt using a non-loopback HTTP public origin also timed out; its app logs were not retained, so the exact cause was not confirmed. The succeeding rerun kept the network internal and used loopback from a shared namespace. A subsequent bootstrap **failed** because PHP warnings preceded its JSON output and the custom HTTP factory was bound under the wrong container key, so the synthetic CA was not applied. Sending PHP warnings to stderr and binding the factory by its actual class fixed the harness; verified TLS and untrusted-certificate rejection both passed. These were test setup failures, not successful acceptance results.

## Repeat the isolated drill

Build the DevLab image first and ensure the selected application checkout has an appropriate local `vendor` directory. The locally available tools image must contain Go and Python 3; the PHP and tools images must already exist. Compare the application's lockfile and installed dependencies separately before interpreting results. The script does not fetch images or change the application checkout.

```sh
python3 scripts/verify-senaei-sms.py \
  --app-repository /path/to/senaei/backend \
  --source-ref <selected-commit> \
  --image <local-devlab-image>
```

The adapter captures messages only. It does not issue provider callbacks; its accepted count and limits are simulator-specific. Repeated accepted requests are not idempotent, and an ambiguous post-capture failure followed by a retry can create duplicate captures. Live QA settings, queues, full dependencies, other callers, network policy and delivery behavior require separate verification.
