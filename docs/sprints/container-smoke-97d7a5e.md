# Updated local Docker and Podman smoke

Snapshot: 12 November 2026. These checks cover an isolated image, not full container, deployment, CI, security or provider compatibility acceptance. The [previous image evidence](container-smoke-bb8f5b2.md) is retained separately.

- **Source:** clean `git archive` of `97d7a5eef2e88f6ccd2fc4f89e28d64a95b7e3fe`, 395 tracked files, source-context manifest SHA-256 `a37afa15cf95fbb003c18d4b7dc885189e19122b61be61d5a64d12c854131e6b`.
- **Docker build:** **PASS**, local tag `mim-devlab-local:codex-20261112-97d7a5e`, manifest-list digest `sha256:986cf291f7e0c7120cadf2ba96642b332e7923bd8808b940a8d5510eb04dabe3`, image configuration digest `sha256:92a8dd45b1d1dd2066b494879b5df0b214f03bb847d316a2f09971eabae77a01`.
- **Docker runtime:** **PASS**, user `65532:65532`, read-only root filesystem, writable temporary filesystem and no network; readiness, login page, PWA manifest, service worker and protected/non-overwriting Web Push key generation succeeded.
- **Podman 6.0.2:** **PASS**, the same image configuration ran with the same user, read-only root and no network; readiness and PWA manifest succeeded. The temporary image and archive were removed and the machine returned to its prior stopped state.
- **Docker capture drills:** **PASS** for the [four HTTP transport boundaries](shared-http-transport-verification.md) and the [observed Senaei SMS source subset](senaei-sms-verification.md) using synthetic data on internal networks with verified TLS. The Senaei drill's local dependencies differ from the QA lockfile.
- **Browser boundary:** the HTML preview safety check was performed on native binaries corresponding to the code change; [content evidence](content-safety-verification.md) records the limitations. The Chrome PWA push simulation was last performed on `fb9fdde`; a real phone and push service were not tested.

The Docker image remains available locally for review. The Dockerfile uses mutable base-image tags and package upgrades, so reproducible builds and dependency disposition remain open under M2.4 and M2.6. Full shared-mode messaging flow, external push service, GitLab and actual deployment were not exercised by these container smokes.
