# JSON email blind-copy setting

Date: 14 November 2026. Starting candidate: `0ebd5a1`. The local JSON email adapter now honors an explicitly supplied `mail_settings.bcc` setting through the existing capture, callback and scheduling paths. The official [client contract](https://github.com/sendgrid/sendgrid-csharp/blob/main/src/SendGrid/Helpers/Mail/SendGridMessage.cs) specifies that this setting applies only to the first personalization; the official [Node client types](https://github.com/sendgrid/sendgrid-nodejs/blob/main/packages/helpers/classes/mail.d.ts) represent it as an enable flag and an email string.

- **FAIL, then PASS:** The starting adapter accepted the setting while silently omitting its recipient from capture metadata. Focused handler checks now cover standalone, open and local-account modes, multiple recipients and personalizations, a separate environment, a single callback event sequence for the additional recipient, and private raw MIME without blind-copy headers or addresses.
- **PASS:** An enabled setting requires a valid email string and counts toward the existing recipient cap. A duplicate within the first personalization is rejected. Malformed, null, ambiguous, invalid-Unicode and unknown fields return HTTP 400 without capture; disabled settings add nothing. Viewer and revoked credentials remain denied. An injected SQLite error rolls back the batch, and a retry succeeds after the fault is removed.
- **PASS:** A scheduled batch retains its blind-copy metadata after a SQLite storage restart. Both the validation-only header and sandbox setting validate this option without capturing messages. Existing validation-only and footer checks also pass.
- **PASS:** The official Node mail SDK version 8.1.6, running against an isolated source-mounted local runtime, exercised first-personalization behavior, a disabled setting, validation-only mode and duplicate rejection. No image was rebuilt or external provider contacted. The reusable verifier's shell syntax was checked with `bash -n`.

An omitted `enable` defaults to disabled. This is a local simulation of an explicitly requested recipient: it does not invent an account default, create separate delivery, or emulate real delivery or billing. Existing validation-only restrictions on other mail settings remain. Clustered rqlite, browsers, real provider accounts, deployed clients and the full regression suite were not tested for this change; broader provider compatibility remains open.

To repeat the isolated SDK check with `@sendgrid/mail@8.1.6` already installed in a disposable prefix:

```sh
scripts/verify-email-footer-sdk.sh <sdk-prefix> <go-module-cache> <go-build-cache> json-mail-bcc-sdk
```

The verifier uses network-isolated containers and synthetic messages.
