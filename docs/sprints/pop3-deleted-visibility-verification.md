# POP3 session deletion visibility

14 November 2026. [RFC 1939](https://www.rfc-editor.org/rfc/rfc1939#section-5) requires messages marked by `DELE` to disappear from session counts and listings, reject further references, and remain stored until `QUIT`. `RSET` clears the marks.

- **Original failure:** Real plaintext and TLS clients marked message 2 of four, then `STAT` still reported all four messages. The new focused test failed on both transports before the fix.
- **Verified:** In both transports, marking one message updates count and size, hides it from `LIST` and `UIDL` without renumbering the others, and rejects `LIST`, `UIDL`, `RETR`, `TOP` and a repeated `DELE` for that message. Marking all messages produces zero counts and empty listings. `RSET` restores the original IDs, numbering and message retrieval; `QUIT` persists only the new marks.
- **Regression checks:** The existing plaintext/TLS TOP and RETR tests and QUIT failure/disconnect tests passed together with race detection. The extended all-marked case also passed with race detection.

This change covers the current session only. It does not provide a cross-session maildrop lock; the concurrency failure remains documented in `pop3-concurrency-verification.md`.
