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

## HTML preview form and script follow-up

Application source `97d7a5e` adds a response-level sandbox and a second Content Security Policy to `/view/{id}.html`. Forms and message-provided scripts are blocked; the trusted resize helper remains available for `?embed=1`, and ordinary inline image links remain API URLs. The native pre-fix and final test binaries had SHA-256 `eee958c298163f77d92c96173415c1e062940613ef37e8bbbfb27fcf435a5f4f` and `e55a42d4d33ed4b76e6e679589e051d64955db54b36b3ab6054abc754efc8c99`, respectively; the final binary was built from the working tree before the matching source commit. Browser support for the [CSP sandbox](https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/Content-Security-Policy/sandbox) and enforcement of multiple policies are relevant to this boundary; the latter is described in the [W3C CSP Level 3 working draft](https://www.w3.org/TR/CSP/#multiple-policies).

- **Initial FAIL:** in an isolated Chrome profile, a synthetic captured email set its own referrer policy and presented a form targeting `/auth/logout`. Activating the form returned HTTP 204 and ended the synthetic administrator session. Without the referrer-policy override, the same form was rejected with HTTP 403; the override demonstrates why that response alone was insufficient.
- **Initial regression:** an opaque-origin sandbox blocked the form, but authenticated inline images failed to load because the browser did not send the required session on the image request. That version was not kept.
- **PASS:** the final shared-account rerun blocked the form and untrusted inline script; the administrator remained signed in, the synthetic inline image loaded, and an embedded preview delivered its resize message. A standalone Chrome rerun also loaded the inline image, blocked the synthetic script and delivered the embedded resize message. Console entries for the deliberately blocked script and form were expected. Test browser profiles, processes and synthetic data were removed.
- **PASS:** the focused response-policy regression test first failed for both ordinary and embedded previews, then passed. The full `go test -count=1 ./...`, `go vet ./...` and focused race test passed on the fix.

The preview retains the application origin so authenticated inline images continue to work. Ordinary previews do not allow scripts; embedded previews allow only the fixed resize script through the added hash policy and the existing per-response nonce policy. Both policies must reach the browser: deployment proxies must preserve them. Email forms and `<base>` elements no longer operate in this preview. Remote image loading, other active-content paths, cross-browser behavior and production proxy configuration remain open; this check is not a complete content-security audit or an opaque-origin guarantee.
