# Scoped download safety verification

Snapshot: 12 November 2026. Source candidate `fc54837` on `feature/platform-foundation`. These are focused download checks, not a complete malicious-content, resource-limit or legacy-mode security audit.

- **Initial FAIL:** `TestScopedActiveAttachmentIsDownloadedWithoutContentSniffing` showed that a scoped HTML attachment was returned with `Content-Disposition: inline`. Commit `580e7a0` makes scoped attachments downloads and adds `X-Content-Type-Options: nosniff`, while preserving the existing legacy attachment behavior. The same focused test passed afterward.
- **Initial FAIL:** a further scoped raw-email test found the download response lacked `nosniff`. Commit `fc54837` adds it and makes the workspace's **Download raw email** link request the existing download option. The focused test passed afterward.
- **PASS:** Chrome signed into an isolated local fixture and downloaded both a synthetic HTML attachment and an `.eml` raw email without navigating away from the workspace. The temporary browser, server, database and downloaded synthetic files were cleaned up.
- **PASS:** Frontend lint and packaging, the full `go test -count=1 ./...` suite and `go vet ./...` passed on the final source.

The legacy instance-wide attachment endpoint still serves attachments inline for compatibility; its handling of untrusted active content remains an open M1.8/M3.5 review item. This result also does not close malformed MIME, HTML/screenshot rendering, resource limits, logging or broader browser security checks.
