# Migration scripts

- Scripts should be named using semver and have the `.sql` extension.
- Inline comments should be prefixed with a `--`
- All references to tables and indexes should be wrapped with a `{{ tenant "<name>" }}`
- SQLite migrations from version 4.0.0 onward run inside a transaction with their version marker. Keep their SQL transaction-compatible; operations such as changing `PRAGMA foreign_keys` must not be added to these scripts. Earlier migrations retain their historical behavior.
