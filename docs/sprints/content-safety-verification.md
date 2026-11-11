# Scoped download safety verification

Snapshot: 12 November 2026. Source candidate `fc54837` on `feature/platform-foundation`. These are focused download checks, not a complete malicious-content, resource-limit or legacy-mode security audit.

- **Initial FAIL:** `TestScopedActiveAttachmentIsDownloadedWithoutContentSniffing` showed that a scoped HTML attachment was returned with `Content-Disposition: inline`. Commit `580e7a0` makes scoped attachments downloads and adds `X-Content-Type-Options: nosniff`, while preserving the existing legacy attachment behavior. The same focused test passed afterward.
- **Initial FAIL:** a further scoped raw-email test found the download response lacked `nosniff`. Commit `fc54837` adds it and makes the workspace's **Download raw email** link request the existing download option. The focused test passed afterward.
- **PASS:** Chrome signed into an isolated local fixture and downloaded both a synthetic HTML attachment and an `.eml` raw email without navigating away from the workspace. The temporary browser, server, database and downloaded synthetic files were cleaned up.
- **PASS:** Frontend lint and packaging, the full `go test -count=1 ./...` suite and `go vet ./...` passed on the final source.

The legacy instance-wide attachment endpoint still serves attachments inline for compatibility; its handling of untrusted active content remains an open M1.8/M3.5 review item. This result also does not close malformed MIME, HTML/screenshot rendering, resource limits, logging or broader browser security checks.

## Inline attachment follow-up

Application source `bb9677dd95917c5238e259e31409a15ea1fc1b5a` adds a response-level sandbox, blocks remote resources and disables content sniffing for legacy inline attachments while retaining their existing inline disposition and permitting inline styles. Scoped attachments remain downloads. This deliberately prevents external images and other remote resources inside an inline attachment from loading. [MDN documents the CSP sandbox](https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/Content-Security-Policy/sandbox).

- **Initial FAIL:** a focused Go response-policy test found no restrictive attachment-specific CSP. In Chrome, opening a synthetic legacy HTML attachment on `8f944f9` loaded one image from a separate local test server; the pre-existing application CSP blocked its inline script.
- **PASS:** the same Go test passed on `bb9677d`. In Chrome, the synthetic attachment's text still displayed, its script did not execute, and the separate server received zero image requests. A separate synthetic PNG still displayed inline, and the scoped HTML attachment downloaded without navigating away.
- **PASS:** `go test -count=1 ./...` and `go vet ./...` passed on the updated application source. Browser/server fixtures and the synthetic download were cleaned up.

This is a bounded Chrome check of the attachment response, not a comprehensive HTML, SVG, MIME, cross-browser or active-content security review. Legacy inline viewing remains supported; broader rendering, download and compatibility testing remain open under M1.8 and M3.5.
