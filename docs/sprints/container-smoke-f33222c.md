# Local Docker and Podman smoke for bulk deletion

Snapshot: 12 November 2026. These checks cover an isolated image, not complete deployment, CI, security or provider compatibility acceptance. [Previous image evidence](container-smoke-4051958.md) is retained separately.

- **Source:** clean `git archive` of `f33222c4b0bd6b93d10090ffd5aa9efc31add2ed`, 445 tracked files, source-context manifest SHA-256 `749cc97ca8df1ffbc40354d84855c733730124cf995c72d5a3e8cf1bc02ad9f3`.
- **Docker build — PASS:** tag `mim-devlab-local:codex-20261112-f33222c`, manifest-list digest `sha256:ec7f0cb0012c0ec6fdb9fc548f59df1022546132746ad398275b2925eb884c7c`, image configuration digest `sha256:24de5aff5d7d6218b6dd3a5c12cc674dea514de564205f55d251be2f5b04b682`.
- **Docker runtime — PASS:** user `65532:65532`, read-only root filesystem, writable temporary filesystem and no network; readiness, login page, PWA manifest, service worker and protected/non-overwriting Web Push key generation succeeded.
- **Docker deletion workflow — PASS:** synthetic SMTP captures and HTTP deletion requests ran through the packaged standalone image and an isolated client sharing only its loopback namespace. [Deletion evidence](bulk-deletion-verification.md) records the prior failure and the exact cases covered. The timed metrics workflow was not repeated on this image.
- **Podman 6.0.2 — PASS:** the imported Docker archive had the same configuration digest and ran with the same user, read-only root and no network; readiness and PWA manifest succeeded. The imported image and archive were removed, and the machine returned to its previously stopped state. The SMTP/deletion workflow was not run under Podman.

The Docker image remains available locally for review. Its Dockerfile uses mutable base-image tags and package upgrades, so reproducibility and dependency disposition remain open. The build upgraded its cached Alpine zlib package; no claim of a reproducible or vulnerability-free image is made. Real mobile push delivery, an external GitLab pipeline and application deployment were not exercised by these smokes.
