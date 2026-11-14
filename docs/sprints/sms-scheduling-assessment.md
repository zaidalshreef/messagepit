# Scheduled SMS assessment

**Open; not implemented.** The [Messages scheduling contract](https://www.twilio.com/docs/messaging/features/message-scheduling) describes `ScheduleType=fixed`, a Messaging Service and an ISO-8601 `SendAt` between 15 minutes and 35 days ahead. A scheduled resource can be updated to `canceled`, which produces a cancellation status callback. DevLab does not yet simulate this lifecycle or send an SMS.

**Retained rejection — PASS:** `go test ./internal/twilio -run '^TestMessagingServiceSenderCapture$' -count=1` passed against local SQLite in standalone, open and local-account modes. This existing test checks selected nonempty `ScheduleType` and `SendAt` values are rejected rather than treated as an immediate send. The existing SDK fixture also includes a request with both fields; it was not rerun for this assessment.

The existing building blocks are not a complete scheduler:

- SMS create returns an immediately stored SID, while fetch, list and date filtering derive simulated status from creation time. Scheduled and canceled states must persist and appear consistently in all these paths. The existing email queue keeps pending email outside its mailbox, so using it unchanged would not provide this resource contract.
- A bounded durable schedule must arbitrate cancellation against release atomically and recover after restart. Holding delayed work for up to 35 days in the current 16-entry scoped callback queue would reserve capacity needed by unrelated callbacks.
- A cancellation callback needs an event and signature prepared without persisting the sending secret, atomic replacement of pending events, and the existing destination policy, ownership and credential checks. The present callback-event validator does not accept `canceled`.
- Standalone callbacks currently run in memory, and standalone rqlite deliberately skips the scoped callback schema. A complete three-mode design needs appropriate durable standalone behavior and rqlite atomic batches and migration handling rather than relying on SQLite transactions through the rqlite driver.
- Define deletion, body-redaction and manual-status interaction, then verify SDK responses, cross-environment and cancel-versus-release races, authorization/policy revocation, failure recovery, restart and migration. No actual delivery or deployed-client acceptance follows from those tests.
