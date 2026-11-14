# SMTP requested tracking settings

14 November 2026. Starting candidate: `580990d`. SMTP messages now use the same requested-engagement detail as the existing JSON and multipart capture paths. Supported headers and values follow the published [sending-options reference](https://documentation.mailgun.com/docs/mailgun/user-manual/sending-messages/pass-sending-options). These are local capture settings: no tracking pixels are inserted, links rewritten, tracking service contacted, or real engagement inferred.

- **FAIL, then PASS:** two initial personalized-capture assertions assumed these tracking headers supported recipient substitution, which the existing personalization contract does not provide. Corrected focused checks verify the unchanged shared header through recipient-variable and SMTP API expansion instead.
- **PASS:** focused Go checks cover standalone, open and local-account captures; global and individual values; `Pass`; invalid, empty and duplicate headers; original-header retention; environment isolation; and scheduled warning persistence after closing and reopening SQLite. Invalid requests remain capturable and show an unavailable-settings warning.
- **PASS:** existing multipart tracking tests and targeted frontend lint, formatting and production build pass. The detail is available in both legacy and scoped inboxes; unsupported fields remain in the original message source.

These checks use synthetic messages and local SQLite. Browser interaction, actual SMTP socket clients, clustered rqlite, process-kill recovery and the full regression suite were not verified for this change. Previous captures are not backfilled. A rollback or reindex with older code can lose newly stored metadata.

A follow-up preserves an explicit individual `Pass` as unspecified even alongside an overall request; a global-only request remains readable. Focused SMTP, MIME and JSON tracking checks passed after the change.
