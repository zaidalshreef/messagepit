# Requested tracking settings in prebuilt MIME

14 November 2026. Starting candidate: `1285517` plus the integrated SMS status and MIME tag work. Prebuilt email uploads now use the same `X-Mailgun-Track`, `X-Mailgun-Track-Opens` and `X-Mailgun-Track-Clicks` parser as SMTP. These are requested settings only: DevLab does not add pixels, rewrite links, contact a tracking service or establish real engagement.

- **PASS:** synthetic uploads in standalone, open and local-account modes retain the original headers and display the captured settings, while a viewer cannot create a capture and another environment remains empty.
- **PASS:** recipient-variable uploads use each rendered recipient header. Repeated or unsupported header values retain the capture and set the existing unavailable-settings warning. When any multipart tracking option is supplied, the form options take precedence as a set and the original MIME headers remain available.
- **PASS:** focused SMTP tracking and multipart tracking-option tests pass after moving the parser into the shared email adapter. Existing capture-size limits remain in force; optional header-derived settings are omitted with a warning if they exceed the remaining personalized batch budget.

This is a local DevLab convenience, not a claim about external-provider HTTP header handling. Scheduled uploads, rqlite, a real SDK or browser and the full regression suite were not verified in this slice. Older captures are not backfilled.
