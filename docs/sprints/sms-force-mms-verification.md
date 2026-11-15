# Explicit MMS request boundary

This records the earlier rejection boundary. The subsequent [forced-MMS workflow](sms-forced-mms-workflow.md) implements a local simulation and replaces that rejection for valid requests.

The [Messages API](https://www.twilio.com/docs/messaging/api/message-resource) describes `SendAsMms` as a request to send a message as a single MMS even without media. DevLab captures supported media URLs but does not implement that forced-MMS behavior. It now rejects `SendAsMms=true` before capture or callbacks instead of silently treating it as an ordinary SMS. Omitted or `false` values keep the existing SMS/media behavior. Malformed, repeated, differently cased field names and query/form duplicates are rejected; the local error is not a claim about an external provider's error code.

**Behavior change:** callers that previously received a successful capture after explicitly requesting forced MMS now receive HTTP 400. Existing captures are unchanged. No carrier message is sent or billed.

- **FAIL before the fix, then PASS:** enabled and malformed requests previously returned HTTP 201 and created captures in standalone, open and local-account modes. Focused checks now cover rejection without capture or callback, normal SMS recovery, duplicate input, viewer denial and environment isolation. The existing smart-encoding checks also pass through the shared boolean-option validation.
- A network-isolated standalone runtime and Twilio Node SDK 6.3.0 verify `false` and `true` request handling. Other SDKs, actual MMS delivery and broader provider behavior remain unverified.
