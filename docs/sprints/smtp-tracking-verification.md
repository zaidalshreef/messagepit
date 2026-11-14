# SMTP requested tracking settings

14 November 2026. Starting candidate: `580990d`. SMTP messages now use the same requested-engagement detail as the existing JSON and multipart capture paths. Supported headers and values follow the published [sending-options reference](https://documentation.mailgun.com/docs/mailgun/user-manual/sending-messages/pass-sending-options). These are local capture settings: no tracking pixels are inserted, links rewritten, tracking service contacted, or real engagement inferred.

- **FAIL, then PASS:** two initial personalized-capture assertions assumed these tracking headers supported recipient substitution, which the existing personalization contract does not provide. Corrected focused checks verify the unchanged shared header through recipient-variable and SMTP API expansion instead.
- **PASS:** focused Go checks cover standalone, open and local-account captures; global and individual values; `Pass`; invalid, empty and duplicate headers; original-header retention; environment isolation; and scheduled warning persistence after closing and reopening SQLite. Invalid requests remain capturable and show an unavailable-settings warning.
- **PASS:** existing multipart tracking tests and targeted frontend lint, formatting and production build pass. The detail is available in both legacy and scoped inboxes; unsupported fields remain in the original message source.

These checks use synthetic messages and local SQLite. Browser interaction, actual SMTP socket clients, clustered rqlite, process-kill recovery and the full regression suite were not verified for this change. Previous captures are not backfilled. A rollback or reindex with older code can lose newly stored metadata.

A follow-up preserves an explicit individual `Pass` as unspecified even alongside an overall request; a global-only request remains readable. Focused SMTP, MIME and JSON tracking checks passed after the change.

## Additional SMTP header format

The shared detail now also captures the open and link settings from `X-PM-TrackOpens` and `X-PM-TrackLinks`. The supported values follow the provider's published [open-tracking](https://postmarkapp.com/developer/user-guide/tracking-opens/tracking-opens-per-email) and [link-tracking](https://postmarkapp.com/developer/user-guide/tracking-links) references. For link modes, this local parser accepts the documented capitalization. Duplicate, empty or unsupported values are retained in the original MIME and flagged as unavailable. If both supported header formats supply tracking settings, their precedence is unspecified locally, so the detail reports ambiguity; a `Pass` value that supplies no setting can coexist with the other format.

- **FAIL on `701e24f`, then PASS:** the new header values were ignored in standalone, open and local-account captures. The focused rerun checks those modes, all four link values, false and true opens, duplicate/invalid/mixed inputs, unchanged MIME, cross-environment isolation and both existing personalization paths. Existing SMTP and JSON tracking tests also passed. A loopback TCP SMTP client also captured these headers in all three modes.
- These are synthetic local capture checks, not evidence of recipient engagement. Browser interaction, historical captures, clustered rqlite and the full regression suite remain unverified.
