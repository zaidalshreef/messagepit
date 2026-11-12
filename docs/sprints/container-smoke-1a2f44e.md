# Local Docker and Podman smoke for validated bulk deletion

Snapshot: 12 November 2026. These checks cover an isolated image, not complete deployment, CI, security or provider compatibility acceptance. [Previous image evidence](container-smoke-f33222c.md) is retained separately.

- **Source:** clean `git archive` of `1a2f44e27c2e07e1ec0213946fdbc873ef66170e`, 447 tracked files, source-context manifest SHA-256 `cb97e55026b5d2cc624f3bcfc407f0a1ae6083fa994f8942ee078d9cb251d0f2`.
- **Docker build — PASS:** tag `mim-devlab-local:codex-20261112-1a2f44e`, manifest-list digest `sha256:e14cd70c458164ff502b92265b880e8c273c1b7a1490d15756c9b9717809fd9f`, image configuration digest `sha256:51d592b21ef10850fbfd4986b3b058093629446e20b2561339c55c15bbbc2e3c`.
- **Docker runtime — PASS:** user `65532:65532`, read-only root filesystem, writable temporary filesystem and no network; readiness, login page, PWA manifest, service worker and protected/non-overwriting Web Push key generation succeeded.
- **Docker deletion workflow — PASS:** synthetic SMTP captures and HTTP deletion requests ran through the packaged standalone image and an isolated client sharing only its loopback namespace. The prior `f33222c` image failed the additional null-entry case. [Deletion evidence](bulk-deletion-verification.md) records the other failures and cases. The timed metrics workflow was not repeated on this image.
- **Podman 6.0.2 — PASS:** the imported Docker archive had the same configuration digest and ran with the same user, read-only root and no network; readiness and PWA manifest succeeded. The imported image and archive were removed, and the machine returned to its previously stopped state. The SMTP/deletion workflow was not run under Podman.

The Docker image remains available locally for review. Its Dockerfile uses mutable base-image tags and package upgrades, so reproducibility and dependency disposition remain open. The build upgraded its cached Alpine zlib package; no claim of a reproducible or vulnerability-free image is made. Real mobile push delivery, an external GitLab pipeline and application deployment were not exercised by these smokes.
