# Updated local Docker and Podman smoke

Snapshot: 12 November 2026. These checks cover an isolated image, not full container, deployment, CI, security or provider compatibility acceptance. The [previous image evidence](container-smoke-97d7a5e.md) is retained separately.

- **Source:** clean `git archive` of `c3870ce0d4d128540d69f6d0720c30d0a9c6df72`, 398 tracked files, source-context manifest SHA-256 `71b4397bc899d5c815e655a3eccc8d0151cfa09fdf01a7a4e99cffe7adc47fc6`.
- **Docker build:** **PASS**, local tag `mim-devlab-local:codex-20261112-c3870ce`, manifest-list digest `sha256:cf664c01755779d13e77e0581a2b9cc2dacefca5423151d6bce18126fd3f8ebb`, image configuration digest `sha256:1d105a2b1e44a43fb27d44b3ce973df0be33c76bbba2fcc378b1bd9b95b01cfc`.
- **Docker runtime:** **PASS**, user `65532:65532`, read-only root filesystem, writable temporary filesystem and no network; readiness, login page, PWA manifest, service worker and protected/non-overwriting Web Push key generation succeeded.
- **Podman 6.0.2:** **PASS**, the same image configuration ran with the same user, read-only root and no network; readiness and PWA manifest succeeded. The temporary image and archive were removed and the machine returned to its prior stopped state.
- **Offline inspection drill:** **PASS** for synthetic SMTP capture, selected non-global IPv4/NAT64 link rejection, public-address policy distinction and cleanup. [Inspection evidence](inspection-network-verification.md) records the two preceding failures, source identities and untested ranges. The test client was mounted separately and is not part of this image.
- **Earlier bounded checks:** the [four-channel transport and observed Senaei SMS drills](container-smoke-97d7a5e.md) passed on the preceding application image. The HTML preview browser check used native binaries corresponding to `97d7a5e`; the PWA push simulation was last performed on `fb9fdde`. These checks were not repeated on this image, and real mobile push remains unverified.

The Docker image remains available locally for review. The Dockerfile uses mutable base-image tags and package upgrades, so reproducible builds and dependency disposition remain open under M2.4 and M2.6. A real GitLab pipeline, external push service and application deployment were not exercised by these container smokes.
