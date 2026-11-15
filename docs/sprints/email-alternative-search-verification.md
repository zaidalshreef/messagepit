# Search both email body alternatives

New captures add both the decoded plain-text body and text extracted from the
HTML body to the existing email search index. A message is returned once even
when both alternatives match. Ordinary search and negative terms use the same
index in project and standalone inboxes. Parsing and preview selection remain
unchanged. [RFC 2046](https://www.rfc-editor.org/rfc/rfc2046.html#section-5.1.4)
describes alternative representations and notes that their content can differ.

Existing captures are unchanged until the existing stopped-instance `messagepit
reindex /path/to/messagepit.db` command rebuilds their indexes. Reindexing can
broaden positive matches and change exclusion results, including targets of
standalone bulk actions. It also stores the additional searchable text in the
database and backups. No existing user database was reindexed for this change.

- **FAIL, then PASS:** a multipart email whose text and HTML contained
  different synthetic tokens originally returned no results for the text-only
  token and incorrectly remained in its exclusion search. After the change,
  both alternatives, Arabic text, combined terms and exclusions are searchable.
- **PASS:** isolated SQLite checks cover scoped pagination and counts, another
  environment, standalone search, simulated older indexes and reindexing,
  base64-encoded UTF-8 alternatives, and preservation of the original MIME.
- **PASS:** scoped single-channel and combined search handlers return the
  expected capture, deny an ungranted project, and deny access after revocation.
  Existing literal, wildcard, repeated-recipient and attachment-name tests
  also passed in a focused race run.

Tests used temporary SQLite databases and the already running source-mounted
development container. No image was built, and no service was restarted.
This does not establish complete MIME, cross-backend, browser, or Unicode
case-folding coverage; the wider M3.2 and M3.4 tasks remain open.
