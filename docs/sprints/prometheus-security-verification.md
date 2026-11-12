# Shared Prometheus boundary: local verification

Snapshot: 12 November 2026. Application source `e7770eabffb256fea2473fac508173d0a3b8f6b4` restricts a separate shared-mode metrics listener to a resolved loopback address. The later test-only commit `9f29d97` hardens the local drill's interruption cleanup. These are synthetic local checks, not acceptance of an operator's monitoring deployment.

- **Initial failure:** the preceding `6d61eb8` image started shared mode with `0.0.0.0:9090` and returned metrics to an unauthenticated client in another network namespace. Metrics include instance-wide information and tag labels. Initial configuration tests also found wildcard IPv4/IPv6, an unspecified host and a private address were accepted.
- **Configuration rerun — PASS:** shared mode rejects non-loopback separate binds, accepts IPv4 and IPv6 loopback, and resolves and pins a loopback hostname to the checked numeric address before listening. Disabled and integrated modes remain accepted. Standalone wildcard and hostname configurations remain accepted. Hostname rebinding was not exercised with a live DNS adversary; the test verifies the resulting configured address is numeric and loopback.
- **Packaged rerun — PASS:** the clean `e7770ea` Docker image rejected the shared wildcard configuration at startup. A loopback listener returned metrics locally while another namespace could reach the application's health endpoint but not its metrics port. Integrated metrics denied anonymous and project-administrator users and allowed a system administrator. Standalone wildcard metrics remained reachable. The drill used an internal-only network, no published host ports and synthetic accounts.
- **Cleanup failure and rerun:** an initial SIGTERM test interrupted a Docker create operation and left one test-owned container, which was removed. A first cleanup revision still missed that race. Another harness run could not distinguish two concurrent tests. The revised drill labels its resources, lets an in-flight bounded Docker command finish before cleanup, and verifies its own labels are gone. The same SIGTERM and terminal-style SIGINT checks now pass, including while another drill runs. SIGKILL, daemon failure and every interruption point were not tested.
- **Automated checks — PASS:** the full Go suite produced 690 passing test results with no skips or failures, using Go 1.25.14 and `jq`; Go vet and the focused configuration race test passed. [Container evidence](container-smoke-e7770ea.md) records Docker and Podman image identities and their distinct scopes.

Separate metrics remain unauthenticated for processes that can reach the local listener. An operator who exposes them remotely must use an authenticated TLS proxy and secure its local connection. The integrated endpoint is instance-wide and restricted to system administrators in shared mode. Later [metric accuracy checks](prometheus-accuracy-verification.md) cover selected counters and uptime; production monitoring, concurrent bulk deletion and broader observability/privacy review remain open.

To repeat the isolated Docker checks with locally available images:

```sh
python3 scripts/verify-prometheus-boundary.py --image <local-devlab-image> --tools-image <local-python-image>
python3 scripts/verify-prometheus-cleanup.py --image <local-devlab-image> --tools-image <local-python-image>
```
