# Inspecting captured AMP source

The inbox exposes an **AMP source** tab for a captured `text/x-amp-html` MIME alternative, alongside the normal text and HTML views. Source is shown as escaped text, never executed or rendered, and the view does not request AMP resources. It is available in the standalone and project inboxes, using the existing message-detail access controls and scoped rechecks. The [AMP email structure](https://amp.dev/documentation/guides-and-tutorials/learn/email-spec/amp-email-structure) defines the alternative content type; this view is an inspection aid, not an AMP validator or an email-client preview.

Only a single, non-attachment AMP part under `multipart/alternative` is shown. Empty source is still distinguishable from an absent part. If multiple eligible parts exist, the decoded source exceeds 256 KiB, or the MIME parser reports corruption or an unsupported encoding on the part or its ancestors, source is unavailable and the original raw email remains available for inspection. The normal parser's existing limit of 1,000 MIME parts still applies; the source limit bounds the additional detail response, not parsing of the original message. This parser is tolerant and may repair some malformed encodings without reporting them, so the decoded view is not a byte-for-byte copy or an integrity check. Attached content and non-alternative AMP parts are not treated as the message body.

Verification:

- **FAIL, then PASS:** a stored AMP email's ordinary detail response originally omitted decoded AMP. The same test now returns the source while preserving the separate text and HTML fallbacks.
- **PASS:** source, empty source, decoded-size boundary, duplicate parts, parser-reported malformed base64, unknown transfer encoding and charset, attachment isolation, missing or damaged MIME trees, existing part limit and recovery after restoring a damaged record.
- **PASS:** detail reads in standalone, open and local-account modes; cross-environment and ungranted access denial; in-flight grant, account, session, token and ownership changes, cancellation and sign-out. Immediate and scheduled local captures retain inspectable source in all three modes.
- **PASS:** frontend lint and build; server-side rendering of the shared view escaped script and image markup and made no fetch requests, and a template check confirmed the standalone panel uses text interpolation without executable or fetching elements.
- **NOT VERIFIED:** real-device interaction, AMP validation, AMP rendering, external mail delivery and full application regression.
