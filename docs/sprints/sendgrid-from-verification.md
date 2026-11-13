# SendGrid personalized sender verification

Date: 13 November 2026. Starting candidate: `e135d10` plus this change. All accounts, messages and listeners were synthetic and isolated; the real provider was not contacted.

- **FAIL, then PASS:** Standalone, open-workspace and local-account captures ignored per-personalization senders and used the global sender. Invalid sender objects were accepted and stored. Focused tests now verify recipient-to-sender mapping, global fallback, Arabic display names and validation before any batch capture.
- **FAIL, then PASS:** SendGrid Node SDK 8.1.6 reproduced the wrong sender against a source archive of `e135d10`, then passed against the updated source-mounted listeners in local-account and open-workspace modes. The fixture also rechecked selected attachment, inline image, personalized subject, viewer-denial and environment-isolation behavior.
- **PASS:** A Chromium walkthrough checked the personalized and default sender in the scoped capture list and detail. The selected Arabic sender fit a 320-pixel Arabic, right-to-left dark layout. This is not physical-device or cross-browser acceptance.
- **PASS:** The full Go test suite, `go vet` and focused SendGrid race test passed using Go 1.25.14. No application image was rebuilt.

The [SendGrid documentation](https://www.twilio.com/docs/sendgrid/for-developers/sending-email/personalizations) requires sender-domain alignment and a verified domain for its service. DevLab deliberately does not authenticate domains or enforce matching sender domains in this local sandbox; capture is not proof of SendGrid delivery. Other overrides, templates, scheduling, client versions and full response parity remain open.
