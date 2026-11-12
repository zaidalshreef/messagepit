# Local Docker and Podman smoke for metric accuracy

Snapshot: 12 November 2026. These checks cover an isolated image, not complete deployment, CI, security or provider compatibility acceptance. [Previous image evidence](container-smoke-e7770ea.md) is retained separately.

- **Source:** clean `git archive` of `405195872452b7dd42d2adb02fae686f04fe91ff`, 439 tracked files, source-context manifest SHA-256 `0d8e11a6c04960bdfdf27c93bd96b6eadca6d92bd6f17efe2894d2e70f272778`.
- **Docker build — PASS:** tag `mim-devlab-local:codex-20261112-4051958`, manifest-list digest `sha256:2b02f02b75365feeecf57207eb1a984038bf27510880d3e3e0b2f8cc060519ff`, image configuration digest `sha256:900f29e3f1a2ffc5ab4c84063bb3b34efe46586d9530ddb04024994560493106`.
- **Docker runtime — PASS:** user `65532:65532`, read-only root filesystem, writable temporary filesystem and no network; readiness, login page, PWA manifest, service worker and protected/non-overwriting Web Push key generation succeeded.
- **Docker metrics workflow — PASS:** the separately mounted `e3cb4fc` fixture exercised real SMTP captures across three updater intervals, checked values and repeated metrics-access boundaries. [Accuracy evidence](prometheus-accuracy-verification.md) records the preceding failures and limits.
- **Podman 6.0.2 — PASS:** the imported Docker archive had the same configuration digest and ran with the same user, read-only root and no network; readiness and PWA manifest succeeded. The imported image and archive were removed, and the machine returned to its previously stopped state. The timed metrics workflow was not rerun under Podman.

The Docker image remains available locally for review. Its Dockerfile uses mutable base-image tags and package upgrades, so reproducibility and dependency disposition remain open. The build upgraded its cached Alpine zlib package; no claim of a reproducible or vulnerability-free image is made. Real mobile push delivery, an external GitLab pipeline and application deployment were not exercised by these smokes.
