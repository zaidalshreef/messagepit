# Updated local Docker and Podman smoke

Snapshot: 12 November 2026. These checks cover an isolated image, not full container, deployment, CI, security or compatibility acceptance. The [previous image evidence](container-smoke-8f944f9.md) is retained separately.

- **Source:** clean `git archive` of `bb9677dd95917c5238e259e31409a15ea1fc1b5a`, 372 tracked files, source-context manifest SHA-256 `ec1d756725999e8c88136c6e29180b33cdbe088469d4b9d1a9ea7ec547b804d8`.
- **Docker build:** **PASS**, local tag `mim-devlab-local:codex-20261112-bb9677d`, manifest-list digest `sha256:d3c4845ccc10e47524ab8839be1ae092bc26c1d08a3c9c18bb49619969208276`, image configuration digest `sha256:442ab2dce5d8f8abd9b1e1e8c280f567acc270b0297d2a3e739154acc807639d`.
- **Docker runtime:** **PASS**, user `65532:65532`, read-only root filesystem, writable temporary filesystem and no network; local readiness, login page, PWA manifest, service worker and protected/non-overwriting Web Push key generation succeeded.
- **Podman 6.0.2:** **PASS**, the same image configuration digest ran with the same user, read-only root and no network; readiness and PWA manifest succeeded. The temporary image and archive were removed and the machine returned to its prior stopped state.
- **Browser boundary:** the Chrome PWA push simulation was last performed on `fc54837`; subsequent application changes addressed SMTP line limits and attachment response policies. The current source passed a focused attachment browser check, but this image smoke did not repeat the PWA push simulation. A real phone and push service were not tested.

The Docker image remains available locally for review. The Dockerfile uses mutable base-image tags and package upgrades, so reproducible builds and dependency disposition remain open under M2.4 and M2.6. Full shared-mode messaging flow, external push service, GitLab and actual deployment were not exercised by these container smokes.
