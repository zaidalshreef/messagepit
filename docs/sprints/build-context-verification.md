# Docker build-context verification

Snapshot: 12 November 2026. Tests used application source `cf375b88d2ff9672e034addb27aa7e965e8ed8e0`, synthetic files and isolated local builds. No real credentials or application data were used. The passing candidate overlaid the revised `.dockerignore`, SHA-256 `8d29ad125295e27e80a69bcf608574ee1bbbb66cb232874daab7ceed3ff9da64`, on that source archive.

- **Original context — FAIL:** Docker and Podman `COPY` probes found all 15 synthetic local files in the old context, including an environment file, Git configuration, a database backup, nested dependencies and untracked web assets. An initial Docker probe had malformed Dockerfile newlines and did not reach the context check; the corrected rerun produced the findings.
- **Application exposure — FAIL and rerun:** an image built from the old context embedded two synthetic untracked files in its web assets. In standalone mode, `/dist/context-canary.js` and `/api/v1/context-canary.key` both returned HTTP 200 with the synthetic content. The initial full-build attempt included an incomplete synthetic `.git` directory, causing Go's VCS stamping to fail; removing that fixture let the application-level test run. With the revised allowlist, both paths returned 404 and the PWA manifest and service worker returned 200. Test containers and tagged images were removed.
- **Revised context — PASS:** the repeatable Docker and Podman probes checked that 15 synthetic files were excluded and 19 representative application inputs remained available. The first Podman candidate omitted four required nested files; a subsequent Docker candidate exposed four synthetic files and another exposed files inside directories named like source files. The final rules passed both engines. The Podman runner also rejected the historical context and removed its test image after normal completion, failure and SIGTERM. Its machine returned to its previously stopped state.
- **Cleanup interruption reporting — PASS:** a separate synthetic Podman-command harness sent SIGTERM while image cleanup was in progress. The earlier runner completed cleanup but incorrectly reported success; the updated runner completed cleanup and exited with the signal status. This checks runner behavior, not a real Podman image build.
- **Application build — PASS:** a full Docker build with the final rules and standalone runtime check passed. The Docker probe checks that its Alpine 3.23.3 base is available locally, disables networking for the build step and uses cache-only output. The Podman probe inspects a scratch image archive; it did not build or run the complete application.
- **Clean candidate — PASS:** both context probes passed on clean commit `04930b80eeea06670ea24c2f76cfcd62b5bbc5e6`. Its separately built [application image](container-smoke-04930b8.md) passed a loopback Docker capture workflow and a narrower Podman runtime smoke. These checks do not establish a full Podman application build.

The allowlist permits Go, UI source and specifically named static assets needed by the current Dockerfile. A secret placed inside an allowed source file, or saved with an allowed source name, can still be sent to the builder. Review source inputs before building; update `.dockerignore` when the application gains a new source directory or asset, and test the actual build. Dockerfile-specific ignore files may override the root `.dockerignore`. Mutable image tags, package upgrades and `npm install` still prevent a reproducible-build claim.

To repeat the filtering probe with an existing local image containing `/bin/sh`:

```sh
python3 scripts/verify-build-context.py --engine docker --base-image alpine:3.23.3
python3 scripts/verify-build-context.py --engine podman
```

The probe tests a clean `git archive HEAD` with the working-tree `.dockerignore`; it does not build uncommitted application source or prove that all possible secret names are excluded. Docker documents [build contexts and ignore-file precedence](https://docs.docker.com/build/concepts/context/).
