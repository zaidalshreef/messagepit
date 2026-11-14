# Duplicate custom email headers

Date: 14 November 2026. Starting candidate: `c3b6fa1`. This is a local validation rule for the existing shared email capture, not a claim about every external provider response.

The JSON email adapter now rejects duplicate names inside each custom-header object before decoding that object into a map. This includes identical names, escaped spellings and case variants. Separate message-level and personalization-level header objects may still use the same name: the personalized value takes precedence for that recipient, consistent with the [documented personalization model](https://www.twilio.com/docs/sendgrid/for-developers/sending-email/personalizations). Null header objects retain their existing behavior.

- **FAIL, then PASS:** duplicate root or later-personalization header names, an escaped duplicate and a duplicate that replaced a null value were accepted and captured in standalone, open and local-account modes. A future-dated ambiguous request also entered the queue. The same requests now return HTTP 400 without new captures or scheduled jobs.
- **PASS:** a valid retry preserves the shared header for both recipients, a personalized override for one recipient and the root value for the other. Null header objects remain accepted. Viewer denial and other-environment isolation passed. The first reproduction's precedence assertion included captures from the earlier failing cases; the rerun identifies the valid retry by its own subject.
- **PASS:** the complete `internal/sendgrid` Go test package passed in a network-disabled container using existing dependencies.
- **Limits:** other user-supplied JSON maps keep their existing parsing rules. No live provider, full application regression or deployed runtime was tested.
