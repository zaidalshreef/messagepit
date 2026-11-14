# Repeated SMTP application tags

14 November 2026. Starting candidate: `17f0101`. The [published sending-options reference](https://documentation.mailgun.com/docs/mailgun/user-manual/sending-messages/pass-sending-options) describes repeated `X-Mailgun-Tag` headers. DevLab now adds these values to the same email tags used by other clients, without creating a new tag system.

- **PASS:** focused Go checks cover repeated and exact-duplicate headers, Unicode MIME words, coexistence with the previously supported single tag and category headers, invalid values, field count and combined limits. If one source is invalid or over the limit, previously valid sources remain and the existing incomplete-tags warning is set.
- **PASS:** synthetic standalone, open and local-account captures retain the headers and support exact-tag search; an unrelated environment cannot find the tags. Existing SMTP category checks and selected multipart tag checks passed.

The local request limit is 10 header fields, with the existing shared tag limits applied after merging. Invalid or excessive values remain in the captured raw message and do not reject an otherwise valid email. Older captures are not backfilled. SMTP socket clients, scheduled/personalized capture for this header, clustered storage, browser interaction and the full regression were not tested in this slice.
