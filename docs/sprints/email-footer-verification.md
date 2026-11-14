# Captured email footers

Date: 14 November 2026. Owner: messaging. Starting candidate: `f5adc13`. The supported JSON mail request can append a supplied text or HTML footer to the existing captured content; no separate inbox or account setting is created. The [Mail Send reference](https://www.twilio.com/docs/sendgrid/api-reference/mail-send/mail-send) describes the footer option. All content and recipients in these checks were synthetic.

- **FAIL, then PASS:** The local adapter accepted but ignored enabled footers in standalone, open and local-account modes, including a queued message. The focused rerun checks text and HTML, Arabic, different personalizations, shared bodies without duplicate footers, disabled settings, the existing template renderer, and release from the existing local queue. Another environment remains empty.
- **PASS:** Malformed, ambiguous, null, invalid-Unicode and oversized footer fields return HTTP 400 without capture. The maximum 64 KiB field is accepted; a batch whose expanded content exceeds 32 MiB returns HTTP 413 before storing a recipient. A matching non-UTF-8 content type is rejected. An injected SQLite failure rolled back the local-account batch; a valid retry succeeded after the fault was removed. Existing validation-only checks passed with their restriction on other mail settings intact.
- **PASS:** An isolated source-mounted runtime and the official Node SDK `@sendgrid/mail@8.1.6` captured an enabled footer and omitted a disabled footer. The SDK itself rejected a non-boolean flag before a network request. The first fixture incorrectly expected that malformed flag to reach the server and return HTTP 400; the corrected fixture passed. Handler tests separately verify the server's HTTP 400 behavior. No external provider was contacted or image rebuilt.
- **PASS:** HTML placement checks cover documents, fragments and tag-like text inside comments and scripts. The existing Go HTML tokenizer is reused; existing scoped preview protections remain responsible for rendering untrusted HTML.

`enable` defaults to false in this local simulation when absent; empty footer fields do nothing. Supplied footer strings are literal, inserted after template rendering and personalization, and are limited to existing matching content parts. This does not emulate account-wide defaults, all HTML repair or insertion behavior, non-UTF-8 matching parts, SMTP footer filters, other provider options, actual delivery or billing. An enabled validation-only request cannot include this setting. No browser, clustered rqlite, full regression or deployed-client test was run for this change; M3.3 remains open.

To repeat only the isolated SDK check with `@sendgrid/mail@8.1.6` already installed in a disposable prefix:

```sh
scripts/verify-email-footer-sdk.sh <sdk-prefix> <go-module-cache> <go-build-cache>
```

The verifier creates network-isolated containers and synthetic data. Its shell syntax was checked with `bash -n`; ShellCheck was unavailable on the host during this run.
