# Local Docker and Podman smoke

Snapshot: 12 November 2026. These checks cover an isolated image smoke, not full container, deployment, CI, security or compatibility acceptance.

- **Source:** clean `git archive` of `2634e7794b857cc08e66edd4f842c671de2d10c7`, 354 tracked files, source-context manifest SHA-256 `4ab326edf434fd917bb0ff6718c44829b2a6c234a0245012e36641c55d786405`. No local application repository or synthetic database was included in the build context.
- **Docker build:** **PASS**, local tag `mim-devlab-local:codex-20261112-2634`, image manifest-list digest `sha256:3ca61104b132f82c9a4bf4856559a092678b303d28e48dde7c212e62d2b4e13a`, image configuration digest `sha256:737f2b0cbbce76a79197121371f10d45c5f3cc2f3209bd6a450e8738ccfbb9a7`.
- **Docker runtime:** **PASS**, user `65532:65532`, read-only root filesystem, writable temporary filesystem and no network; local readiness, login page, PWA manifest, service worker and protected/non-overwriting Web Push key generation succeeded.
- **Podman 6.0.2:** **PASS**, the same image configuration digest ran with the same user, read-only root and no network; readiness and PWA manifest succeeded. The temporary image and archive were removed and the machine returned to its prior stopped state.

The Docker image remains available locally for review. The current Dockerfile uses mutable base-image tags and package upgrades; a reproducible-build and dependency review remain open under M2.4 and M2.6. The full shared-mode messaging flow, external push service, GitLab and actual deployment were not exercised by these container smokes.
