# SMTP STARTTLS session reset

14 November 2026. Starting candidate: `9665bd1`. This change completes the selected STARTTLS session-reset behavior; it does not close the full SMTP compatibility matrix.

After a successful STARTTLS handshake the existing SMTP listener now discards the previous greeting, authentication, username, envelope and client-supplied XCLIENT identity. A client must greet again before sending mail and, when authentication is required, authenticate again. The trace returns to the socket peer unless an authorized proxy supplies new client information after TLS. If a TLS handshake fails, the connection closes rather than accepting further plaintext SMTP commands. Optional plaintext, required STARTTLS and implicit TLS configuration remain available. This follows [RFC 3207 section 4.2](https://www.rfc-editor.org/rfc/rfc3207#section-4.2).

- **FAIL, then PASS:** real local TCP and certificate-verified TLS sessions reproduced reuse of the pre-TLS greeting and authentication. The rerun rejects a premature MAIL command, clears the old envelope and trusted proxy identity, and captures only the new authenticated or unauthenticated transaction.
- **FAIL, then PASS:** a synthetic TLS handshake without a server certificate left its SMTP connection open. The rerun closes the connection; an older unit test that expected a plaintext 403 and a subsequent QUIT was updated to check closure.
- **PASS:** a two-environment local-account test authenticated to the first environment before TLS, then reauthenticated to the second after TLS. Only the second environment received the capture; revoking its credential prevented a further capture. The test uses an explicitly trusted synthetic certificate.
- **PASS:** focused STARTTLS tests and the `internal/smtpd` Go package passed in a source-mounted, network-isolated Go 1.25.14 container. The complete package run preceded the added two-environment test; that test passed separately on the same application code. No application image was rebuilt or preview restarted.

This evidence does not establish all SMTP commands, deployed-client compatibility, every TLS deployment topology, or broader release readiness. The overall M3.1/M8.4 provider work remains open.
