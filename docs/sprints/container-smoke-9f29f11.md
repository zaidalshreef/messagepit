# Local Docker and Podman smoke for selected-email deletion

Snapshot: 12 November 2026. These checks cover an isolated image, not complete deployment, CI, security or provider compatibility acceptance. [Previous image evidence](container-smoke-1a2f44e.md) is retained separately.

- **Source:** clean `git archive` of `9f29f11b3e296cbebbaa9c857301912f71f528d6`, 448 tracked files, source-context manifest SHA-256 `06bb05e65ca1561b996b906a391fe7f52d4f6fbf668384a386d4b2b59cd02a4b`.
- **Docker build — PASS:** tag `mim-devlab-local:codex-20261112-9f29f11`, manifest-list digest `sha256:bacdc1507a3ed903ca38c4028d3833ae56dbd970373ac6a20a06a7123b24290c`, image configuration digest `sha256:6c45de5c4e51311600c6b031646e7704107b5d08554484c487d76b0d36f6618b`.
- **Docker runtime — PASS:** user `65532:65532`, read-only root filesystem, writable temporary filesystem and no network; readiness, login page, PWA manifest, service worker and protected/non-overwriting Web Push key generation succeeded.
- **Docker deletion workflow — PASS:** synthetic SMTP captures and HTTP deletion requests ran through the packaged standalone image and an isolated client sharing only its loopback namespace. [Deletion evidence](bulk-deletion-verification.md) records the previous failures and local concurrent SQLite test; the packaged drill did not exercise simultaneous deletes. The timed metrics workflow was not repeated on this image.
- **Podman 6.0.2 — PASS:** the imported Docker archive had the same configuration digest and ran with the same user, read-only root and no network; readiness and PWA manifest succeeded. The imported image and archive were removed, and the machine returned to its previously stopped state. The SMTP/deletion workflow was not run under Podman.

The Docker image remains available locally for review. Its Dockerfile uses mutable base-image tags and package upgrades, so reproducibility and dependency disposition remain open. The build upgraded its cached Alpine zlib package; no claim of a reproducible or vulnerability-free image is made. Real mobile push delivery, an external GitLab pipeline and application deployment were not exercised by these smokes.
