# Application email categories in the shared tag workflow

Status: implemented and locally verified on 14 November 2026 on the working tree based on `315da1b`. This is a bounded local email-capture workflow; it does not establish delivery or full provider compatibility.

## Contract

Categories supplied at the message level of the supported JSON email API become ordinary MIM DevLab tags on each resulting message, in standalone, open and local-account modes. They use the existing inbox display, exact filtering, editing, project ownership and storage path. Case and literal Unicode are retained. The original decoded categories remain in the existing `X-SMTPAPI` MIME header, so the existing standalone event callback continues to receive that header's values. Changing an inbox tag does not rewrite that header.

The shared tag representation accepts up to 20 unique, case-sensitive names, each at most 1,000 Unicode code points and 4,000 UTF-8 bytes, with a combined limit of 16,000 bytes. Names cannot be blank or contain control characters. The previously accepted local API remains tolerant of category arrays that do not fit these rules, including exact duplicates: the email is captured, no partial category list is added to its tags, and `CaptureTagsUnavailable` directs the existing UI to the original header. Empty or omitted arrays have no warning. A scoped expanded batch remains limited to 32 MiB. Existing application-metadata copies are allocated first; a tag copy that cannot fit is omitted with the same warning. Category data can contain sensitive information and may remain in MIME, tags, event callbacks and backups.

The actual [Mail Send API](https://www.twilio.com/docs/sendgrid/api-reference/mail-send/mail-send) describes at most ten unique categories per message, each no longer than 255 characters, and its [error reference](https://www.twilio.com/docs/sendgrid/api-reference/mail-send/errors#categories-errors) specifies ASCII-only categories. DevLab deliberately retains its previously tolerant local contract and its shared tag limits; a locally accepted category list is not proof that a real provider will accept it. Malformed category JSON types still receive the existing 400 response.

Earlier captured messages are not backfilled. This change did not convert direct SMTP `X-SMTPAPI` headers into inbox tags; the later [SMTP follow-up](smtp-category-tags-verification.md) covers that separate path. Real provider delivery, provider-side category analytics, other email formats and broader compatibility remain open.

## Local verification

- **FAIL, then PASS:** the first regression test showed missing tags in standalone, open and local-account modes. The same test now verifies multiple recipients, case-distinct names, literal Arabic, raw header preservation, exact filtering and environment isolation.
- **PASS:** synthetic SQLite cases cover absent, blank, duplicate, control, oversized, 20-tag and 16,000-byte boundaries. Previously accepted but unrepresentable lists remain captured with a warning and no partial tag representation. Invalid JSON types do not create a capture.
- **PASS:** injected tag-link failures leave the scoped batch unchanged, including message and tag tables. A local token revoked during insertion causes rollback; the request succeeds after removing the fault. Standalone saves recipients individually, so a later failure can leave an earlier capture and a retry can create duplicates. Viewer credentials cannot capture messages.
- **FAIL, then PASS:** a 200-recipient near-limit batch initially let new tag copies displace metadata that previously fit. Reserving the existing metadata first fixes the regression. The same test verifies both available and unavailable tag outcomes, all captures, and the original header; the prior metadata-budget test also passes.
- **PASS:** the official Node client version 8.1.6 sent synthetic requests to source-mounted open and local-account workspaces on a network-disabled container stack. The check verifies category tags, exact filtering, raw header retention, cross-environment isolation, unavailable fallback, viewer denial and token revocation. It makes no real provider request.
- **PASS:** local Chromium exercised the existing tag display, literal rendering, exact filter and unavailable warning in disposable standalone, open and local-account workspaces. Arabic dark layout was checked at 320 CSS pixels; this is not a full accessibility, native-language or physical-device review.
- **PASS:** an isolated pinned rqlite node exercised the standalone API, category tags, injected tag failure and retry three times, with database identity and container cleanup verified. Full Go tests, focused race checks and Go vet were run locally against the source-mounted application.
- **PASS:** the source-mounted preview restarted and returned readiness; integrity-checked database snapshots had matching schema and contents across 23 tables. Its frontend asset matched the existing local build. No synthetic test data was added to the preview, and no image was rebuilt.

To repeat the isolated SDK check with existing local images and caches:

```sh
scripts/verify-sendgrid-categories.sh <sdk-directory> <go-module-cache> <go-build-cache>
```

The SDK directory must contain the installed Node mail client and its dependencies. The verifier uses the local `golang:1.25.14` and `node:22-bookworm-slim` images without pulling them, creates disposable network-disabled workspaces and uses only synthetic accounts and messages.
