# Updated local Docker, Podman and PWA smoke

Snapshot: 12 November 2026. These checks cover an isolated image and browser smoke, not full container, deployment, CI, security or compatibility acceptance. The [earlier image evidence](container-smoke-2634.md) is retained separately.

- **Source:** clean `git archive` of `fc54837adc1498d5f4233b36e5f344c8ebf01dc0`, 365 tracked files, source-context manifest SHA-256 `bb25d7212bb1be6ce2ad59a3c61a9ce7238284d95a73290b9795ee2ef145596d`.
- **Docker build:** **PASS**, local tag `mim-devlab-local:codex-20261112-fc54837`, manifest-list digest `sha256:9cb51aeb356c0c37d046ed1fcce7d7a68f4944d22aa704ba167337adf2803b22`, image configuration digest `sha256:63d455d01f5baf78c9929f8cfdf98757d385998b78508b6e1519843325378878`.
- **Docker runtime:** **PASS**, user `65532:65532`, read-only root filesystem, writable temporary filesystem and no network; local readiness, login page, PWA manifest, service worker and protected/non-overwriting Web Push key generation succeeded.
- **Podman 6.0.2:** **PASS**, the same image configuration digest ran with the same user, read-only root and no network; readiness and PWA manifest succeeded. The temporary image and archive were removed and the machine returned to its prior stopped state.
- **Chrome PWA simulation:** **PASS** on a local binary built from the same application source with a locally packaged frontend: sign-in, simulated closed-page push, disabled/stale activation suppression, narrow navigation and generic offline behavior. The browser subscription and push delivery were simulated; a phone and live push provider were not tested.

The Docker image remains available locally for review. The Dockerfile uses mutable base-image tags and package upgrades, so reproducible builds and dependency disposition remain open under M2.4 and M2.6. The full shared-mode messaging flow, external push service, GitLab and actual deployment were not exercised by these container smokes.
