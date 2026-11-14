# Email event receiver settings

Date: 14 November 2026. Starting candidate: `adc203e`; policy-loading refactor: `3aa7291`. Workspace administrators can approve email event receivers independently for each environment. Existing operator files take precedence, and events are simulated rather than evidence of email delivery.

- **PASS:** focused open and local-account checks cover settings, stale edits, project-administrator denial, incoming-email policy separation, environment isolation, operator precedence, persistence and migration cleanup. With no approved event policy, captures remain available without event jobs.
- **PASS:** a synthetic email API capture produced separate processed and delivered events for To, Cc and Bcc recipients without exposing other recipients or the message body. Local-account events passed independent ECDSA verification over the timestamp and raw bytes using the [documented signature format](https://www.twilio.com/docs/sendgrid/for-developers/tracking-events/getting-started-event-webhook-security-features); open-workspace events without a key were unsigned.
- **PASS:** removing a receiver after an in-flight request stopped its retry; restoring it allowed a new sequence to complete. An injected queue-write failure returned a generic error and rolled back the capture; a later capture succeeded after repair.
- **PASS:** three scheduled-capture paths preserved their envelope recipient when a managed policy was enabled after scheduling. Focused checks also covered event scenarios and metadata, legacy scheduled-recipient behavior, existing SMTP and multipart recipient contracts, configuration validation, frontend lint and build, and OpenAPI references.

An in-flight request cannot be recalled. In workspace mode, a configured email event signing key is now validated at startup even when no receiver has been approved. Browser interaction, deployed clients, multi-instance operation and the full regression remain unverified.
