# Tags in prebuilt MIME uploads

14 November 2026. Starting candidate: `c4eb041`. Prebuilt MIME uploads now use the same `X-Mailgun-Tag` header parser and shared email tags as SMTP captures. Form `o:tag` values remain the first source; exact duplicates are merged. This is a local DevLab convenience and does not claim that an external provider treats these MIME headers as HTTP sending options.

- **PASS:** focused synthetic checks cover single uploads in standalone, open and local-account modes, repeated headers, duplicates across form and headers, retained raw headers, exact search, environment isolation and viewer denial.
- **PASS:** recipient-variable uploads use each rendered recipient header. Invalid, excessive or over-budget optional headers retain valid form tags and set the existing incomplete-tags warning. Existing SMTP tag and selected personalized MIME tests pass after sharing the parser.

The existing 10-field header limit, shared 20-tag and byte limits, and capture batch limits apply. Older captures are not backfilled. Scheduled upload/restart, external SDKs, rqlite, browser interaction and the full regression suite were not verified in this slice.
