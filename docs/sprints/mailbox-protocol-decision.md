# Mailbox protocol decision

**Status:** selected standalone and configuration checks passed; M3.6 remains open. Candidate: `c090d77` plus this documentation and the open-workspace configuration test.

DevLab already has one standalone POP3 implementation backed by its mailbox. It is disabled without configured POP3 credentials or a nonempty bind address. It may use plaintext or implicit TLS according to configuration. Its legacy credentials are not environment-scoped, and workspace configuration rejects them in both local-account and open-workspace modes. DevLab does not implement IMAP. Do not expose a shared mailbox protocol until project/environment ownership, permissions, active-session revocation, concurrency and deletion semantics can be enforced and checked against the existing inbox.

## Reuse assessment

- [smtp4dev](https://github.com/rnwood/smtp4dev) offers IMAP, POP3, authentication and multiple mailboxes in a separate server. It is a useful reference or isolated test fixture, but it has its own mailbox and lifecycle; scope, revocation and consistency with DevLab have not been demonstrated.
- [GreenMail](https://greenmail-mail-test.github.io/greenmail/) provides SMTP, POP3 and IMAP with per-user mailboxes and TLS in a separate Java server. It can serve as an isolated protocol-test fixture, but the same ownership and consistency questions apply. Its published container defaults include disabled authentication; those defaults are not an authorization model for a shared DevLab workspace.
- The [go-imap server package](https://pkg.go.dev/github.com/emersion/go-imap/v2/imapserver) is a possible Go-level building block for a future adapter backed by DevLab storage. The v2 package is prerelease; API stability, supported operations, licensing, data model, performance and session revocation need evaluation before adoption.

Decision: keep the existing standalone POP3 path and do not add a second inbox or an unscoped IMAP listener now. When an actual IMAP client workflow is selected, first evaluate the reusable server package against the existing storage and authorization contract, comparing an isolated external fixture where helpful. No new dependency or external service is installed by this decision.

## Focused evidence

- The existing `TestPOP3` passed on an isolated local SQLite database and a local TCP listener. It covers incorrect and correct passwords, listing and retrieving messages, UIDL, deletion on quit and RSET. It does not prove the entire POP3 standard, TLS, concurrent clients or all failure cases.
- The existing local-account configuration check rejects unscoped POP3 credentials. The new `TestOpenWorkspaceRejectsUnscopedPOP3Credentials` checks the same boundary for open workspaces. These are configuration checks, not long-lived scoped-session or deployed-network tests.
- IMAP candidates were assessed from their official documentation; no candidate was installed or run. The broader Mailpit compatibility matrix, POP3 TLS and protocol coverage, and any shared IMAP implementation remain unverified. No broad regression suite was run for this decision.

A later [POP3 TLS and framing follow-up](pop3-tls-top-verification.md) verifies the configured implicit-TLS listener, untrusted-certificate rejection, TOP and RETR with synthetic local clients. It does not establish the complete protocol or concurrent mailbox semantics.

The [maildrop concurrency reproducer](pop3-concurrency-verification.md) shows that concurrent POP3 and HTTP deletion can invalidate an active snapshot. Storage-wide coordination and recovery remain open; a POP3-only lock would not close that gap.
