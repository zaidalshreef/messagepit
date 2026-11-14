# SMTP sender rejection recovery

Date: 14 November 2026. Starting candidate: `e7e5a9a`. [RFC 5321](https://datatracker.ietf.org/doc/html/rfc5321#section-4.1.1.2) defines MAIL as the start of an envelope and describes when a transaction is in progress. DevLab continues to tolerate a replacement MAIL before any recipient is accepted. If that replacement has an invalid sender or triggers a simulated sender failure, it now clears the previous uncommitted sender rather than letting later commands use it.

- **FAIL, then PASS:** With an earlier MAIL accepted and no RCPT yet, a missing, invalid or oversized replacement address returned an error but the next RCPT previously returned 250 using the stale sender. The same happened after an injected temporary sender failure. Focused local TCP checks now receive 503 for RCPT and DATA after each rejection, then complete a new message with the correct sender and recipient.
- **PASS:** A malformed second MAIL after a recipient was already accepted still returns the existing 503 and preserves the original envelope for DATA. Existing SIZE rejection, valid MAIL replacement and DATA recovery checks pass.
- **PASS:** Standalone, open and local-account captures over local TCP recover after an invalid sender without crossing environments. The scoped authenticated session remains authenticated during recovery, and a revoked credential cannot store another message. A focused race-enabled check passed for the synthetic temporary sender failure.

These checks cover the selected MAIL rejection paths and local SQLite workspaces. They do not establish full SMTP conformance, external delivery, clustered rqlite or full regression results.
