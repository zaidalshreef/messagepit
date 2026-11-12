# Updated local Docker and Podman smoke

Snapshot: 12 November 2026. These checks cover an isolated image, not full container, deployment, CI, security or provider compatibility acceptance. The [previous image evidence](container-smoke-c3870ce.md) is retained separately.

- **Source:** clean `git archive` of `82063aa8fe8012f6d1ae6599d64703cc8c77d557`, 403 tracked files, source-context manifest SHA-256 `7bc3e12e7f8ad4b2533a013046b3698659ed3d361b1a14f795adf87f2ce0a3bf`.
- **Docker build:** **PASS**, local tag `mim-devlab-local:codex-20261112-82063aa`, manifest-list digest `sha256:26ef3aec525305f2aa4abbdfe7817f3205317f68d45d1ca0cffa3df5d706c014`, image configuration digest `sha256:32cd5d92bf5e9ac9f02defe78171d4c5452cd22a4cee700a7ee60a1e082b44e7`.
- **Docker runtime:** **PASS**, user `65532:65532`, read-only root filesystem, writable temporary filesystem and no network; readiness, login page, PWA manifest, service worker and protected/non-overwriting Web Push key generation succeeded.
- **Podman 6.0.2:** **PASS**, the same image configuration ran with the same user, read-only root and no network; readiness and PWA manifest succeeded. The imported test image and archive were removed and the machine returned to its prior stopped state.
- **Offline inspection drill:** **PASS** for synthetic SMTP capture, 11 blocked non-global IPv4/IPv6 links, five public-address policy distinctions and cleanup. The public addresses remained unreachable in the network-disabled container. [Inspection evidence](inspection-network-verification.md) records the preceding failure, sampled registry comparison and DNS fixture. The expanded test client was mounted separately and is not part of this image.
- **Earlier bounded checks:** the [four-channel transport and observed Senaei SMS drills](container-smoke-97d7a5e.md) passed on `97d7a5e`. The HTML preview browser check used native binaries corresponding to `97d7a5e`; the PWA push simulation was last performed on `fb9fdde`. These checks were not repeated on this image, and real mobile push remains unverified.

The Docker image remains available locally for review. The Dockerfile uses mutable base-image tags and package upgrades, so reproducible builds and dependency disposition remain open under M2.4 and M2.6. A real GitLab pipeline, external push service and application deployment were not exercised by these container smokes.
