# Mailpit compatibility baseline

On 12 November 2026, a synthetic SMTP/MIME fixture was sent to isolated standalone instances of MIM DevLab at `05d110d` and Mailpit `v1.33.1` (`3bc38efc5c4687659b9099eb2c8d8f6e76113f11`). The upstream macOS ARM64 release archive was verified against its GitHub release SHA-256, `15703838762355d42befeb1c942f3a5cc53bcf1fa3ba6abc216a05dd254a8ac2`. Both instances accepted the SMTP envelope and exposed the message through `GET /api/v1/message/latest`.

- **FAIL — Bcc preservation:** with an existing Bcc header and a second envelope-only recipient, Mailpit exposed both blind recipients. DevLab exposed only the original recipient and produced a malformed leading comma in the raw Bcc header.
- **FAIL — encoded attachment filename:** Mailpit exposed the attachment named `café.txt` from an RFC 2231 `iso-8859-1` filename parameter. DevLab omitted the attachment from its message response.
- **PASS, limited scope:** the tested sender display name, subject, text body and empty-mailbox `latest` response agreed. This is not a complete SMTP, MIME or upstream API compatibility matrix.

The isolated test processes were stopped after the comparison. The synthetic fixture, upstream checkout and response samples were retained in the local `mailpit-upstream-v1.33.1.JU7sae` working directory. The two failures remain open for implementation and focused reruns; no compatibility pass is claimed for them.
