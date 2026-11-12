# Local Docker and Podman smoke for session transport

Snapshot: 12 November 2026. These checks cover an isolated image, not complete deployment, CI, security or provider compatibility acceptance. [Previous image evidence](container-smoke-812d5cb.md) is retained separately.

- **Source:** clean `git archive` of `6d61eb85144b9a5f5fc111dc59fd35cc29650eb3`, 429 tracked files, source-context manifest SHA-256 `3423aaf7793a093c59ba68fb582bff1f4d50c64ec8ba2120df1862a55b94022f`.
- **Docker build — PASS:** tag `mim-devlab-local:codex-20261112-6d61eb8`, manifest-list digest `sha256:64c33d798e3a4e6ce395dd98dd4787f18f62063921ae0ee5f2b74ce7eee775bd`, image configuration digest `sha256:8a578812a6d2be1c08a5e977e4086ce4a613827bdd3e0f2d4afed134e2a9447a`.
- **Docker runtime — PASS:** user `65532:65532`, read-only root filesystem, writable temporary filesystem and no network; readiness, login page, PWA manifest, service worker and protected/non-overwriting Web Push key generation succeeded.
- **Docker transport workflow — PASS:** a separate internal-only network verified remote plaintext session denial, a verified TLS proxy, four scoped capture listeners and token revocation. [Session evidence](session-transport-verification.md) records the initial failures, fixture correction and limitations.
- **Podman 6.0.2 — PASS:** the imported Docker archive had the same configuration digest and ran with the same user, read-only root and no network; readiness and PWA manifest succeeded. The imported image and archive were removed, and the machine returned to its previously stopped state. The full transport drill was not rerun under Podman.

The Docker image remains available locally for review. Its Dockerfile uses mutable base-image tags and package upgrades, so reproducibility and dependency disposition remain open. Real mobile push delivery, an external GitLab pipeline and application deployment were not exercised by these smokes.
