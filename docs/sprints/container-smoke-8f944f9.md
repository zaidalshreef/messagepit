# Updated local Docker and Podman smoke

Snapshot: 12 November 2026. These checks cover an isolated image, not full container, deployment, CI, security or compatibility acceptance. The [previous image and browser evidence](container-smoke-fc54837.md) is retained separately.

- **Source:** clean `git archive` of `8f944f9b106eae5176d26900a7ea00605e53229a`, 368 tracked files, source-context manifest SHA-256 `4746344b9c15c11e75a2b3a16dddd13b80d70dd4bb8860983ee10050ca9b26e8`.
- **Docker build:** **PASS**, local tag `mim-devlab-local:codex-20261112-8f944f9`, manifest-list digest `sha256:3f63fd0fcf35c9ba1f2906c269b673e0c306ab62e294e3e808e1ae963df27185`, image configuration digest `sha256:b16e1d56122dcaed115605c6b2715a5a291a682cb62a10ea02ceb809e47ad968`.
- **Docker runtime:** **PASS**, user `65532:65532`, read-only root filesystem, writable temporary filesystem and no network; local readiness, login page, PWA manifest, service worker and protected/non-overwriting Web Push key generation succeeded.
- **Podman 6.0.2:** **PASS**, the same image configuration digest ran with the same user, read-only root and no network; readiness and PWA manifest succeeded. The temporary image and archive were removed and the machine returned to its prior stopped state.
- **Browser boundary:** the Chrome PWA simulation was last performed on `fc54837`. The subsequent application change was the SMTP command-line limit; this image smoke did not repeat the browser push simulation. A real phone and push service were not tested.

The Docker image remains available locally for review. The Dockerfile uses mutable base-image tags and package upgrades, so reproducible builds and dependency disposition remain open under M2.4 and M2.6. Full shared-mode messaging flow, external push service, GitLab and actual deployment were not exercised by these container smokes.
