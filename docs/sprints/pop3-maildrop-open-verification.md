# POP3 maildrop-open failure

14 November 2026. [RFC 1939](https://www.rfc-editor.org/rfc/rfc1939#section-4) requires a negative response when the authenticated maildrop cannot be opened.

- **Original failure:** Real plaintext and TLS clients received `+OK` to `PASS` even though a synthetic malformed mailbox row made the maildrop unreadable.
- **Verified:** Both transports now receive a generic `-ERR`, remain outside the transaction state, and cannot issue `STAT`. After the fixture is repaired, the same connection can authenticate, list and retrieve its four synthetic messages. The error response does not disclose the malformed data.
- **Regression checks:** The focused failure/recovery, TLS client, shared-configuration rejection, deletion visibility and QUIT-failure tests passed with race detection. This does not address the separate cross-session maildrop-lock gap.
