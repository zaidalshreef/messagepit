# SMTP categories in the shared tag workflow

Status: implemented and locally verified on 14 November 2026 on the working tree based on `8355359`. This is a bounded local capture and event-simulation workflow, not proof of external delivery or complete provider compatibility.

**Later contract change:** [SMTP recipient scheduling](smtp-api-recipient-scheduling.md) rejects malformed, repeated, ambiguous, invalid-Unicode and oversized `X-SMTPAPI` objects before capture. Valid JSON objects with unrepresentable category values still use the warning behavior below. The verification entries here describe the earlier candidate and retain its historical results.

## Contract

New SMTP messages can contain one `X-SMTPAPI` JSON header with a `category` string or array of strings. [The SMTP category reference](https://www.twilio.com/docs/sendgrid/for-developers/sending-email/categories) illustrates a string, while [the header reference](https://www.twilio.com/docs/sendgrid/for-developers/sending-email/building-an-x-smtpapi-header) illustrates an array. Representable categories appear as ordinary MIM DevLab tags and use the existing exact filter and project permissions. The original message header remains available in raw MIME. Existing messages are not backfilled.

The parser accepts a single UTF-8 header value up to 32 KiB after unfolding, including valid JSON Unicode escapes and folded header whitespace. A missing or empty header, an absent category or an empty category array adds no tags and no warning. It treats category keys case-insensitively, so duplicate or case-variant category keys are ambiguous. Repeated headers, malformed JSON, invalid UTF-8 or surrogate escapes, unsupported category types, null entries, duplicate category values or values outside the shared tag limits add no categories and set `CaptureTagsUnavailable`; they do not reject an otherwise valid message. The shared limits are at most 20 distinct case-sensitive tags, 1,000 Unicode code points and 4,000 UTF-8 bytes per tag, and 16,000 bytes in total. DevLab's local rules differ from the external provider's published limits.

The established `X-PM-Tag` source and categories are checked independently. A valid source remains visible if the other is invalid, with the warning retained. Exact duplicates across the two valid sources are merged. If their combined tags exceed the shared limits, the original `X-PM-Tag` is kept, all categories are omitted and the warning is set. Tags and their message use the existing atomic storage and credential recheck. In standalone mode, legacy automatic tagging still runs after capture, so a later error can leave a stored message and a retry can create duplicates.

The standalone simulated email-event callback now preserves a single-string category as a string, and a category array as an array, with its `unique_args`. This fixes an earlier loss of both values for the string form. Project-scoped captures do not invoke the global standalone callback. Its legacy parser remains more permissive than tag indexing for malformed or ambiguous headers, so its simulated values can differ from the inbox warning. Delivery, broader event behavior and durable callbacks remain open.

## Local verification

- **FAIL, then PASS:** valid single and list categories were absent from the inbox in standalone, open and local-account tests. The same tests now cover case-distinct and Unicode values, folded JSON, exact filtering, source coexistence, original headers and cross-project isolation.
- **PASS:** focused tests cover empty and absent values, malformed and duplicate category keys, repeated and oversized headers, invalid Unicode and types, 20-tag and 16,000-byte limits, and retaining independently valid tags when another source is invalid. Injected failure on the second tag link and in-flight token revocation roll back the message and tags; retry and database restart retain them.
- **FAIL, then PASS:** a single-string category previously caused the simulated event to lose both its category and `unique_args`. The focused local receiver test and the real standalone SMTP socket drill now verify both event shapes and arguments; existing array-shaped events remain covered.
- **PASS:** the source-mounted socket verifier exercised standalone, open and local-account modes over plaintext SMTP, and local-account mode with certificate-verified STARTTLS and implicit TLS. It checks category tags, exact filtering, raw headers, invalid fallback, project isolation, viewer rejection and revocation. The standalone drill also receives the simulated events through a loopback-only synthetic receiver.
- **PASS:** local Chromium exercised the existing tag display, exact filtering, safe literal rendering and warnings in disposable standalone, open and local-account workspaces. Arabic dark layout was checked at 320 CSS pixels; this is not a full accessibility, native-language or physical-device review.
- **PASS:** the pinned isolated rqlite verifier exercised the SMTP tag and category workflow with and without compression, injected tag and storage failures, retry and reindexing, three times. Full Go tests, focused race checks, Go vet, frontend lint and shell checks were run locally.
- **PASS:** the source-mounted preview restarted and returned readiness. Integrity-checked database snapshots matched in schema and contents across 23 tables, and the frontend asset matched the local build. No test data was added to the preview, and no image was rebuilt.

To repeat the isolated socket checks with cached Go dependencies, a local `golang:1.25.14` image, Docker and OpenSSL:

```sh
scripts/verify-smtp-categories.sh <go-module-cache> <go-build-cache>
```

The verifier creates synthetic workspaces and a short-lived test certificate, uses network-disabled containers and cleans up the containers and certificate afterwards. It does not contact a real provider.
