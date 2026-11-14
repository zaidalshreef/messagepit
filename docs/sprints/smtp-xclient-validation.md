# SMTP trusted-proxy argument validation

14 November 2026. Starting candidate: `877f222`. A trusted local proxy can no longer terminate the SMTP process with a malformed `XCLIENT ADDR` or `XCLIENT NAME` argument. The listener validates a complete trusted command before applying its address or name; a malformed, duplicate or invalid supported field returns SMTP 501 and leaves the previous identity unchanged. A corrected command can be sent on the same connection.

The existing `ADDR` and `NAME` subset supports numerical IPv4 and IPv6, including `IPV6:` notation, short addresses and hostnames, and case-insensitive unavailable markers. An unavailable address restores the socket peer; an unavailable name displays `unknown`. Reverse lookup now respects the listener's existing `DisableReverseDNS` setting. Well-formed other attributes are still ignored for compatibility. Untrusted peers retain the existing behavior: their XCLIENT data is ignored and the listener responds 250.

- **FAIL, then PASS:** a real loopback SMTP client sending `XCLIENT ADDR` to a trusted listener caused an index-out-of-range panic in an isolated subprocess. The rerun returns 501 and continues the session.
- **PASS:** local SMTP checks cover missing and malformed arguments, duplicate supported attributes, invalid IPs and hostnames, no partial updates, corrected IPv4 and IPv6 commands, sequential attributes, unavailable markers and untrusted peers. Existing STARTTLS reset and scoped-credential tests also passed on the changed SMTP code.

The [Postfix XCLIENT reference](https://www.postfix.org/XCLIENT_README.html) informed the input and address checks. This is not a complete XCLIENT implementation: the listener does not advertise XCLIENT, decode xtext, apply other attributes, perform the Postfix greeting reset or return its success code. Full SMTP/provider compatibility and release acceptance remain open.
