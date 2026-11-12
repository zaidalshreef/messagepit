# Scoped search cancellation: local verification

On 12 November 2026, a synthetic SQLite function made search queries slow enough to cancel after they started. Before the change, the email, SMS, webhook and combined-search API checks all failed: each handler continued running and returned capture content after cancellation.

After the change, the same four checks passed. Separate SQLite checks canceled each channel while it waited for the only database connection and confirmed that subsequent searches could use the connection. The full Go suite, `go vet ./...`, and focused race-detector tests passed. Test records were synthetic.

The request context now reaches the scoped search transaction, page, count and email tag lookups. A canceled search returns no partial page. The later [combined-search follow-up](scoped-search-snapshot-verification.md#combined-search-snapshot-and-access-follow-up) checks cancellation during each channel in the shared transaction, and [channel read checks](scoped-channel-access-verification.md) cover the scoped lists. This does not establish cancellation for standalone search or multi-process recovery.
