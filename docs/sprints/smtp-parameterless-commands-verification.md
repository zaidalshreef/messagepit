# SMTP commands without parameters

Date: 14 November 2026. Starting candidate: `9b9f270`. [RFC 5321](https://datatracker.ietf.org/doc/html/rfc5321#section-4.1.1) specifies that DATA, RSET and QUIT do not take parameters unless an extension allows them. The local server offers no such extension and now returns 501 for nonempty arguments, without echoing them. Existing parsing still tolerates trailing whitespace, and NOOP continues to accept an argument.

- **FAIL, then PASS:** After MAIL and RCPT, a local SMTP client previously received 354 for `DATA unexpected`, 250 for `RSET unexpected`, and 221 for `QUIT unexpected`. Those commands now return 501 without entering DATA, clearing the accepted envelope or closing the session. A valid DATA then captures the original sender and both accepted recipients; a valid RSET still clears the next envelope and a valid QUIT closes normally.
- **PASS:** Local TCP checks cover standalone, open and local-account SQLite capture, same-session authentication, and a separate environment. Configured TLS and authentication requirements keep their existing 530 precedence; DATA without an accepted envelope retains its existing 503 response. Existing STARTTLS, DATA, RSET and scoped-auth focused checks pass.
- **PASS:** With synthetic relay and forwarding listeners configured, malformed commands create no capture and make no SMTP connection. The later valid DATA follows the existing automatic paths; the listeners immediately close and do not deliver mail.

These checks cover only the listed command arguments and local recovery. They do not establish full SMTP conformance, real delivery, clustered rqlite or full regression results.
