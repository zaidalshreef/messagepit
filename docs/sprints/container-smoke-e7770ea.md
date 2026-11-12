# Local Docker and Podman smoke for the metrics boundary

Snapshot: 12 November 2026. These checks cover an isolated image, not complete deployment, CI, security or provider compatibility acceptance. [Previous image evidence](container-smoke-6d61eb8.md) is retained separately.

- **Source:** clean `git archive` of `e7770eabffb256fea2473fac508173d0a3b8f6b4`, 434 tracked files, source-context manifest SHA-256 `9bc935d8022b82e68f4400d19e5f5daa6ac12bbc36a66aaf568a9f9020cd94e4`.
- **Docker build — PASS:** tag `mim-devlab-local:codex-20261112-e7770ea`, manifest-list digest `sha256:8f4341e8d15fc001e52cac85b03bf30f8eca91e0665ddc5cdb7658c10c4e5f3c`, image configuration digest `sha256:4a490fe3202bfba6e90f621d633f4419ab22f46de09bbcad3b0a3ead2eb0df73`.
- **Docker runtime — PASS:** user `65532:65532`, read-only root filesystem, writable temporary filesystem and no network; readiness, login page, PWA manifest, service worker and protected/non-overwriting Web Push key generation succeeded.
- **Docker metrics workflow — PASS:** the separately mounted test client and `9f29d97` drill checked shared wildcard rejection, loopback isolation, integrated roles, standalone compatibility and bounded interruption cleanup. [Metrics evidence](prometheus-security-verification.md) records the previous exposure and cleanup failures.
- **Podman 6.0.2 — PASS:** the imported Docker archive had the same configuration digest and ran with the same user, read-only root and no network; readiness and PWA manifest succeeded. The imported image and archive were removed, and the machine returned to its previously stopped state. The full metrics workflow was not rerun under Podman.

The Docker image remains available locally for review. Its Dockerfile uses mutable base-image tags and package upgrades, so reproducibility and dependency disposition remain open. Real mobile push delivery, an external GitLab pipeline and application deployment were not exercised by these smokes.
