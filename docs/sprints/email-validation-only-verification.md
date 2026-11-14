# Local email validation-only requests

**Status:** implemented with focused handler checks; broader compatibility and release acceptance remain open. Starting commit: `ded0007`.

The supported Mail Send request may set `mail_settings.sandbox_mode.enable` to `true` to check the locally supported fields without capturing, scheduling or generating email callbacks. The successful response is HTTP 200 with no body. An omitted or false flag retains ordinary local capture and its HTTP 202 response. The behavior follows the response and no-event intent of the provider's [sandbox mode](https://www.twilio.com/docs/sendgrid/for-developers/sending-email/sandbox-mode) within DevLab's documented subset; it does not send email or verify external account configuration.

DevLab applies its existing authentication, field and MIME checks, requires content without a local template, rejects malformed or duplicate sandbox fields and refuses to combine enabled sandbox mode with other mail settings. It resolves and renders its environment-scoped template, unlike the reference sandbox's assumptions about a provider template. Other unsupported request fields may still be ignored; a successful result is not a complete provider validation. Credentials or the open environment are rechecked before the response.

## Focused local evidence

- **Original failure:** synthetic validation-only requests returned HTTP 202 and were captured in standalone, open and local-account modes because the setting was ignored.
- **Handler checks:** the focused Go tests cover enabled immediate and future-scheduled requests, HTTP 200 with no body, malformed settings, missing content, invalid sender, MIME part limits and ordinary capture with the flag disabled. In all three modes, validation requests leave the mailbox, scheduled queue and callback queue empty. A configured scoped callback produces a job on the subsequent ordinary capture, showing that the empty queue is meaningful.
- **Failure and recovery:** with a synthetic database trigger rejecting message inserts, validation-only requests still succeed; ordinary captures fail, then succeed after the trigger is removed. Local-account checks cover missing and viewer credentials, plus revocation after authentication while the request body is read. A scoped template check covers rendering, invalid template data and another environment.
- **Limits:** these are in-process handler checks with isolated SQLite fixtures, run using an existing source-mounted development container. An actual SDK/network client, configured standalone callback delivery, broader provider parity and the full regression suite were not tested for this change. No image rebuild or consumer application change was needed.
