# Duplicate application arguments in JSON email

Date: 14 November 2026. Starting candidate: `57a3ec4`. Verification uses synthetic local captures only.

The JSON email adapter rejects repeated decoded names within each request-level or personalization-level `custom_args` object before creating captures or scheduled jobs. Names remain case-sensitive: `key` and `KEY` are distinct, while `key` and `\u006bey` are duplicates. A personalization can still override the same name from the request-level object. Omitted or null argument objects and previously accepted null values retain their existing handling. Other application maps and the existing request, metadata and capture limits are unchanged.

- **FAIL, then PASS:** an immediate request with a repeated key returned HTTP 202, captured two messages and silently replaced the first value; a scheduled duplicate also entered the queue. The original focused test passed unchanged after the fix. Local logs retain the failure and rerun.
- **PASS:** standalone, open and local-account tests cover repeated and escaped names, a later personalization, mixed immediate/scheduled requests, authorization and environment isolation, valid retries, case-sensitive and Unicode names, cross-level overrides, null values and successful scheduling. The full `internal/sendgrid` package passed, including its existing size and scheduling checks.
- **Limits:** the check applies only to these two `custom_args` locations, not arbitrary nested JSON or template data. No live provider, full application regression or deployed runtime was tested.
