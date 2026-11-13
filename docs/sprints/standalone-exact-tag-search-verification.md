# Standalone exact tag search

Status: the standalone mailbox can filter captured emails by their exact tag name. This is a local DevLab workflow using the same tags as the project inbox; no real mail is delivered.

## Contract

- Selecting a tag in the mailbox sidebar, email list or message view searches for its literal, case-sensitive name. Modified clicks can combine or remove a tag filter with other search terms. An excluded tag is not shown as a positive selection.
- The standalone search expression is `tag-exact:` followed by a JSON string, for example `tag-exact:"release 1"`. JSON escaping preserves quotation marks, backslashes and Unicode. The existing `tag:` search retains its earlier case-insensitive behavior. Invalid exact expressions match nothing, including for unread counts, mark-as-read and deletion.
- The existing search builder applies the same predicate to lists, counts and bulk actions. Literal names use bound database parameters. Debug logs no longer print standalone search expressions; search URLs can still be retained by the browser or an intermediary.
- Long tag names are truncated visually in list badges and the sidebar without changing the stored name or filter. The full sidebar name remains available as its title.

## Verification — 13 November 2026

- **FAIL, then PASS:** the earlier standalone search failed to find an application tag containing leading spaces, Arabic, quotes and punctuation. SQLite tests now cover exact names, case variants, a 1,000-character tag, combinations with other terms, exclusions, invalid JSON and surrogate pairs, and preservation of the earlier `tag:` behavior. Invalid filters combined with other terms neither delete nor change read status for unrelated captures.
- **PASS:** the standalone HTTP API test checks the search result and unread count, bulk read, invalid deletion and exact deletion. A separate debug-log check verifies that a synthetic tag does not appear in the tested search, count or deletion messages.
- **PASS:** the pinned isolated rqlite verifier ran the exact-search and bulk-action storage test three times, along with its existing storage checks. Database identity and container cleanup passed. Shared project environments use SQLite and retain their separately tested scoped filtering.
- **FAIL, then PASS:** a browser check showed an excluded tag as if it were positively selected. The corrected standalone navigation preserves the exclusion and its modified-click removal. Chromium also exercised literal Unicode and punctuation, case-sensitive names, list and detail links, a long tag, and a 320-pixel dark mobile layout in a disposable workspace. A long tag initially overflowed the older layout; its badge and sidebar text are now bounded.
- **PASS:** the full Go suite, focused race tests, Go vet, frontend build and lint passed. The UI detector reported 68 existing findings elsewhere in the shared stylesheet and none on the changed styles or components; those existing findings remain open. The source-mounted preview was backed up before restart, with data and schema compared after startup. No image was rebuilt.

The tests use synthetic data and cover local SQLite and one pinned rqlite node. Other browsers, physical devices, multi-process operation, reverse proxies and their request-line limits, broader search and cross-page snapshot behavior, and deployed applications remain unverified. The existing standalone automatic-tag path can still return a failure after a message was saved, as described in [application tag verification](application-email-tags-verification.md).
