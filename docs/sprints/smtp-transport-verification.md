# Local SMTP transport verification

Snapshot: 12 November 2026. Application source candidate `8f944f9b106eae5176d26900a7ea00605e53229a` on `feature/platform-foundation`. These checks use synthetic local accounts, service credentials, messages and a temporary certificate; they are not a remote deployment or complete protocol compatibility assessment.

- **PASS — no TLS:** with shared local accounts enabled and no insecure-auth override, plaintext SMTP did not advertise AUTH, rejected a synthetic AUTH attempt and rejected an unauthenticated MAIL command.
- **PASS — required STARTTLS:** before the upgrade the server rejected AUTH and MAIL. A client using normal certificate validation rejected the untrusted synthetic server certificate; another client explicitly trusted that certificate, authenticated, and captured one message in its assigned environment. Incorrect and subsequently revoked credentials were rejected.
- **PASS — implicit TLS:** the client rejected the same untrusted certificate, then explicitly trusted it, authenticated, and captured one message in its assigned environment. Incorrect and revoked credentials were rejected.
- **PASS — cleanup and logs:** the temporary server processes, certificates and SQLite databases were removed; the synthetic account password and token were absent from the tested application logs.

Reproduce with Python 3 and OpenSSL installed, passing a binary built from the candidate under test: `python3 scripts/verify-smtp-tls.py /path/to/messagepit`. The script creates all data in an isolated temporary directory and uses loopback ports. Certificate verification is enabled; no real service credential or external provider is needed.

The earlier [four-channel socket smoke](scoped-capture-verification.md) explicitly enabled insecure SMTP authentication for loopback testing. This separate test does not enable it. M1.9 remains open for other listeners and deployment/proxy configurations; M3.1 remains open for broader SMTP envelope and compatibility coverage. A local certificate and loopback sockets do not establish production certificate provisioning or remote transport behavior.
