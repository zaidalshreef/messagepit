# Local Docker and Podman smoke for absence observations

Snapshot: 12 November 2026. These checks cover an isolated image, not full container, deployment, CI, security or provider compatibility acceptance. [Previous image evidence](container-smoke-6e0de47.md) is retained separately.

- **Source:** clean `git archive` of `812d5cbd619cff9cff641530021b065a5b143a1f`, 426 tracked files, source-context manifest SHA-256 `e95c66fdc4eb8e0f5a13b82674c321fa4d9438067fd1a3f9c3e047296e1a2598`.
- **Docker build — PASS:** tag `mim-devlab-local:codex-20261112-812d5cb`, manifest-list digest `sha256:e7549ebe663a9222ec3061f5d2b53e55791b838ec34a003b3710ddd10a0d5eef`, image configuration digest `sha256:fcb07eb1de078abe030627aaa1d57ab4afd93f24c6ca753688afb9eecdaccde0`.
- **Docker runtime — PASS:** user `65532:65532`, read-only root filesystem, writable temporary filesystem and no network; readiness, login page, PWA manifest, service worker and protected/non-overwriting Web Push key generation succeeded.
- **Docker workflow — PASS:** the separately mounted synthetic client and helper verified pagination, transient SMS rejection, mixed-channel OTP, environment denial and cleanup. [Observation evidence](correlation-observation-verification.md) describes the failed original assertion and its boundaries.
- **Podman 6.0.2 — PASS:** the imported Docker archive had the same configuration digest and ran with the same user, read-only root and no network; readiness and PWA manifest succeeded. The imported image and archive were removed, and the machine returned to its previously stopped state. The complete assertion workflow was not rerun under Podman.

The Docker image remains available locally for review. Its Dockerfile uses mutable base-image tags and package upgrades, so reproducibility and dependency disposition remain open. Real mobile push delivery, an external GitLab pipeline and application deployment were not exercised by these smokes.
