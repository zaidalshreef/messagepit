# Updated local Docker and Podman smoke

Snapshot: 12 November 2026. These checks cover an isolated image, not full container, deployment, CI, security or compatibility acceptance. The [previous image evidence](container-smoke-bb9677d.md) is retained separately.

- **Source:** clean `git archive` of `b8db5d9b4ef6ac1fc7a1497518689d813ef0222b`, 375 tracked files, source-context manifest SHA-256 `e298cdef1631e230fc1f9dce11ae12d783af5a34d07e2bb545b6d9dedb5772cc`.
- **Docker build:** **PASS**, local tag `mim-devlab-local:codex-20261112-b8db5d9`, manifest-list digest `sha256:ecf8d66cb4f958d1ba03734e92b67a636253369e3c5a80a5ea5e3837cc0f6b7b`, image configuration digest `sha256:fbebfbc64e902c6d4804e1b8487665be5bf378c60557ba0e123126b4f8eaa36d`.
- **Docker runtime:** **PASS**, user `65532:65532`, read-only root filesystem, writable temporary filesystem and no network; local readiness, login page, PWA manifest, service worker and protected/non-overwriting Web Push key generation succeeded.
- **Podman 6.0.2:** **PASS**, the same image configuration digest ran with the same user, read-only root and no network; readiness and PWA manifest succeeded. The temporary image and archive were removed and the machine returned to its prior stopped state.
- **Browser boundary:** the Chrome PWA push simulation was last performed on `fc54837`; subsequent application changes addressed SMTP limits, attachment response policies and selected logging. The attachment browser check used `bb9677d`; this image smoke did not repeat the browser tests. A real phone and push service were not tested.

The Docker image remains available locally for review. The Dockerfile uses mutable base-image tags and package upgrades, so reproducible builds and dependency disposition remain open under M2.4 and M2.6. Full shared-mode messaging flow, external push service, GitLab and actual deployment were not exercised by these container smokes.
