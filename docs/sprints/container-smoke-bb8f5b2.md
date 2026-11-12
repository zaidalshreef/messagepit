# Updated local Docker and Podman smoke

Snapshot: 12 November 2026. These checks cover an isolated image, not full container, deployment, CI, security or provider compatibility acceptance. The [previous image evidence](container-smoke-fb9fdde.md) is retained separately.

- **Source:** clean `git archive` of `bb8f5b25df484a6f9324dc9b537bc3cec66e4c04`, 388 tracked files, source-context manifest SHA-256 `15995677ce36fcadad493b168e50fa4b8433a3fa2e5258dc07374eecd1fd99ec`.
- **Docker build:** **PASS**, local tag `mim-devlab-local:codex-20261112-bb8f5b2`, manifest-list digest `sha256:833c612cd435f8894d917e565537144b9ea16bf62ca1ce19f87051520512b8bc`, image configuration digest `sha256:b1826fe23b0a9d4bdc9bf1d5e196be46675f5a133b9233f49325094adf2fef8d`.
- **Docker runtime:** **PASS**, user `65532:65532`, read-only root filesystem, writable temporary filesystem and no network; readiness, login page, PWA manifest, service worker and protected/non-overwriting Web Push key generation succeeded.
- **Podman 6.0.2:** **PASS**, the same image configuration ran with the same user, read-only root and no network; readiness and PWA manifest succeeded. The temporary image and archive were removed and the machine returned to its prior stopped state.
- **Docker SMS drill:** **PASS** for the observed Senaei service subset using synthetic data, an internal network and verified TLS. [SMS evidence](senaei-sms-verification.md) records source, nonmatching local dependencies, negative cases, retry, cleanup and limits.
- **Browser boundary:** the Chrome PWA push simulation was last performed on `fb9fdde`; the attachment browser check used `bb9677d`. This image smoke did not repeat those browser tests; a real phone and push service were not tested.

The Docker image remains available locally for review. The Dockerfile uses mutable base-image tags and package upgrades, so reproducible builds and dependency disposition remain open under M2.4 and M2.6. Full shared-mode messaging flow, external push service, GitLab and actual deployment were not exercised by these container smokes.
