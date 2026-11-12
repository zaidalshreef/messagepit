# Optional remote HTTP: local verification

On 12 November 2026, the previous local-account configuration rejected a remote HTTP public origin and remote HTTP capture credentials. `MP_ALLOW_INSECURE_HTTP=true` now enables those uses when a development deployment chooses HTTP; it does not disable local-account or service-token authentication when those are enabled.

Automated checks passed for remote HTTP sign-in, session use, same-origin checks, environment API tokens and all four HTTP capture adapters. They also confirm that remote HTTP remains rejected by default and invalid credentials remain rejected. The full Go suite, vet and focused race checks passed.

A temporary bind-mounted application and a separate client container then passed a synthetic end-to-end HTTP run: sign-in, credential issuance, authenticated plaintext SMTP, SendGrid, Twilio, OurSMS, webhook capture and scoped search. The two containers communicated over a Docker network, so the client was not a loopback peer. The temporary application and network were removed; no image was rebuilt.

This check does not establish HTTPS or SMTP TLS interoperability. A browser requires a secure context for remote PWA installation and Web Push even when the application permits HTTP.
