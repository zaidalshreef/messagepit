# Multipart email address display names

Date: 14 November 2026. Starting candidate: `58db619`. Tests use synthetic local captures.

The [multipart send reference](https://documentation.mailgun.com/docs/mailgun/api-reference/send/mailgun/messages) supports friendly names in sender and recipient fields. MIM DevLab now applies its existing header rule after decoding display names in the multipart `/messages` sender, To, Cc, Bcc and Reply-To fields. This prevents encoded control characters from bypassing that local rule. Valid quoted, Arabic, encoded and personalized names remain supported; application variable names remain case-sensitive. This is local validation, not a claim of full external-provider validation.

- **FAIL, then PASS:** an isolated baseline reproduced encoded invalid sender names being accepted and captured in standalone, open and local-account modes. The unchanged target now passes. Expanded cases also cover decoded NUL, tab and Unicode control characters in each address field, validation-only requests and scheduled requests without captures or queued jobs.
- **PASS:** authorized retries, valid recipient personalization and scheduling, viewer and invalid-credential denial, other-environment isolation and case-sensitive variables. The complete local multipart adapter package passed.
- **PASS:** the official Node SDK 8.2.2 against a disposable network-isolated standalone listener rejected the invalid encoded name and captured a valid named address without creating an extra capture.
- **Limits:** this change covers `/messages` only; prebuilt MIME uploads and other transports are unchanged. No live provider, external delivery, full application regression or deployed runtime was tested.
