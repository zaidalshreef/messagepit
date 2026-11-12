# Scoped search and download verification

Snapshot: 12 November 2026. Test source: `2201363` on `feature/platform-foundation`. These are local real-SQLite and HTTP integration checks using synthetic content; they do not establish all MIME, pagination, browser rendering or deployment behavior.

`TestLocalSearchAndDownloadsStayWithinEnvironment` **passed** with two projects, distinct email attachments, SMS messages and webhooks; separate local users have one project each, and an auditor and system administrator can access both. It checks:

- Cross-channel and per-channel searches return only the selected environment's matching records and totals.
- Authorized raw email export and attachment download return the expected content. A record ID from the other environment is denied even for a user authorized to both environments or a system administrator.
- Guessed email, SMS and webhook IDs from another environment are denied. Viewer service credentials can search and download only in their assigned environment; anonymous and legacy instance-wide download paths remain restricted.

Existing storage and handler tests cover additional legacy-versus-project ownership, pagination, email headers, HTML-check and attachment paths. The full `go test -count=1 ./...` suite and `go vet ./...` passed with the new test. Later [read-integrity checks](scoped-read-integrity-verification.md) cover selected malformed rows and their redacted errors. The scoped API currently exposes individual raw email and attachment downloads; no bulk project export is claimed. Comprehensive MIME/Unicode and search-pagination behavior remains M3.2 and M3.4, and safe content rendering remains M1.8.
