# Transport modes: local verification

On 12 November 2026, an isolated application with an HTTPS UI and configured capture certificate initially failed an HTTPS capture request: the webhook listener was still speaking HTTP. The same local setup passed after enabling HTTPS for the capture listeners with a separate certificate pair.

A bind-mounted application and a separate client container used a synthetic certificate trusted by the client. The checks covered HTTPS sign-in and its secure cookie, SendGrid, Twilio, OurSMS and webhook capture over HTTPS, and SMTP with required STARTTLS. Plaintext SMTP was rejected in that mode. A separate run passed authenticated SMTP with implicit TLS and rejected a plaintext SMTP greeting. Captured records were verified through scoped search. Certificate verification remained enabled.

[Remote HTTP verification](remote-http-verification.md) records the separate plaintext UI, HTTP capture and SMTP checks. Automated listener tests cover both HTTP and HTTPS; configuration tests cover missing, invalid and valid certificate pairs. The temporary app, test network and certificate were removed. No image was rebuilt.

All enabled HTTP capture APIs currently share one TLS pair and mode. The UI and SMTP settings are independent. Tests do not establish interoperability with every SMTP or HTTP client, a production certificate chain, or PWA push on a physical device.
