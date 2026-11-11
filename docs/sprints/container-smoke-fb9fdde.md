# Updated local Docker and Podman smoke

Snapshot: 12 November 2026. These checks cover an isolated image, not full container, deployment, CI, security or compatibility acceptance. The [previous image evidence](container-smoke-b8db5d9.md) is retained separately.

- **Source:** clean `git archive` of `fb9fdde5fadd8f4cc6790108e692868e1288064a`, 379 tracked files, source-context manifest SHA-256 `3f0aadd1a2597affcd4ceca90048271ad75af789254f7aeda492e3802ce0e764`.
- **Docker build:** **PASS**, local tag `mim-devlab-local:codex-20261112-fb9fdde`, manifest-list digest `sha256:fd5d7477c4a13081a6080cfdb9a9a490fd2b5efdda5337e0fcaae92506dad64a`, image configuration digest `sha256:b3749f19c52864e6d2b7f69e5c0e0fa1049700d984ba912a8e182b2fafde4114`.
- **Docker runtime:** **PASS**, user `65532:65532`, read-only root filesystem, writable temporary filesystem and no network; local readiness, login page, PWA manifest, service worker and protected/non-overwriting Web Push key generation succeeded.
- **Podman 6.0.2:** **PASS**, the same image configuration digest ran with the same user, read-only root and no network; readiness and PWA manifest succeeded. The temporary image and archive were removed and the machine returned to its prior stopped state.
- **Browser boundary:** the Chrome PWA push simulation was last performed on `fc54837`; the attachment browser check used `bb9677d`. Subsequent code changes addressed selected logging and SQLite migration atomicity. This image smoke did not repeat those browser tests; a real phone and push service were not tested.

The Docker image remains available locally for review. The Dockerfile uses mutable base-image tags and package upgrades, so reproducible builds and dependency disposition remain open under M2.4 and M2.6. Full shared-mode messaging flow, external push service, GitLab and actual deployment were not exercised by these container smokes.
