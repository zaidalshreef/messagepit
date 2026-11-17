# MIM DevLab

MIM DevLab is the product name. Existing `messagepit` commands, `MP_` settings, and `X-MessagePit-*` headers remain available for compatibility.

A developer and QA workspace growing from local email, SMS and webhook capture to API mocks, testing workflows and AI assistance. Capture listeners store test traffic locally for inspection.

The messaging foundation builds on [Mailpit](https://github.com/axllent/mailpit) and adds local email and SMS API capture, simulated delivery callbacks, project workspaces and other developer tools.

The [comprehensive plan](tasks/plan.md), [AI platform plan](docs/sprints/ai-platform-plan.md), [application integration review](docs/sprints/external-app-integrations.md), and [tool comparison](docs/sprints/feature-comparison.md) track the wider developer and QA workspace and its current evidence.

![MIM DevLab web UI with Email, SMS and Webhooks tabs and an inbox of captured test emails](server/ui-src/screenshot.png)

## Features

- **Email**: SMTP and selected API capture, an inbox, live updates, search, tagging and optional POP3
- **SMS**: HTTP capture using supported request formats, an inbox and live updates
- **Webhook capture**: Dedicated HTTP server that captures any incoming request on any path/method and displays it in the UI — useful for inspecting outbound webhook calls from your app in development
- **API mocks**: Project environments can return a configured response for an exact method and path while recording the request in the same webhook inbox
- **Delivery callbacks**: Simulated SMS status progressions (`queued` → `sent` → `delivered`) and email event lifecycles, with scenario triggers for failure branches
- **Shared**: Multi-arch Docker image, optional HTTP basic auth, Prometheus metrics

## Ports

| Port | Protocol | Purpose |
|------|----------|---------|
| 1025 | SMTP | Email ingest (mirrors port 25) |
| 1110 | POP3 | POP3 server (optional) |
| 8025 | HTTP | Web UI and management API |
| 8100 | HTTP | Email API capture listener |
| 8200 | HTTP | SMS API capture listener |
| 8201 | HTTP | Additional SMS request formats for project workspaces, loopback by default |
| 8300 | HTTP | Webhook capture — accepts any request on any path/method |

POP3 is available only in standalone mode and starts when POP3 credentials are configured with `MP_POP3_AUTH_FILE` or `MP_POP3_AUTH`. Its default bind is `[::]:1110`; set `MP_POP3_BIND_ADDR` to choose another address. Optional implicit TLS uses both `MP_POP3_TLS_CERT` and `MP_POP3_TLS_KEY`. Shared project workspaces reject these unscoped credentials; environment-scoped POP3 and IMAP are not implemented. A login opens at most 1,000 messages, with separate 128 MiB limits for declared, stored and decoded MIME scanned at login. Larger mailboxes are rejected instead of showing partial results; reduce the mailbox and retry. Concurrent mailbox changes are not locked. See the [mailbox protocol decision](docs/sprints/mailbox-protocol-decision.md) and [maildrop limits](docs/sprints/pop3-maildrop-limits-verification.md) for checked behavior and remaining work.

## Quick Start

```bash
# Docker
docker build -t mim-devlab:local .
docker run -p 127.0.0.1:1025:1025 -p 127.0.0.1:8025:8025 -p 127.0.0.1:8100:8100 \
  -p 127.0.0.1:8200:8200 -p 127.0.0.1:8300:8300 \
  -e MP_SENDGRID_BIND_ADDR=0.0.0.0:8100 mim-devlab:local

# From source
make run
```

Open [http://localhost:8025](http://localhost:8025) in your browser. This example is a local standalone instance; configure shared accounts and a suitable TLS proxy before providing remote access.

The `version` command shows the installed build. Automatic release checks and `version --update` are unavailable because no MIM DevLab release channel is configured; use your normal installation process to update. The legacy `--disable-version-check` option remains accepted for compatibility. API documentation is served locally from the application's `/api/v1/` path.

## SMS Integration

Point your application's Twilio SDK at the SMS ingest server instead of `api.twilio.com`:

```
http://localhost:8200
```

The SMS server implements selected Twilio Messages API operations:

```
POST /2010-04-01/Accounts/{AccountSid}/Messages.json
GET  /2010-04-01/Accounts/{AccountSid}/Messages.json
GET  /2010-04-01/Accounts/{AccountSid}/Messages/{MessageSid}.json
POST /2010-04-01/Accounts/{AccountSid}/Messages/{MessageSid}.json
DELETE /2010-04-01/Accounts/{AccountSid}/Messages/{MessageSid}.json
POST /2010-04-01/Accounts/{AccountSid}/Messages/{MessageSid}/Feedback.json
GET  /2010-04-01/Accounts/{AccountSid}/Messages/{MessageSid}/Media.json
GET  /2010-04-01/Accounts/{AccountSid}/Messages/{MessageSid}/Media/{MediaSid}.json
```

Required form fields: `To`, either `From` or `MessagingServiceSid`, and either `Body` or one or more `MediaUrl` fields. When authentication is configured, it uses HTTP Basic Auth (`AccountSid`:`AuthToken`). In standalone mode, the username must match the account in the request path and the password must match `MP_TWILIO_AUTH_TOKEN`. This single token is shared across account IDs; it is not an account-specific credential. With no token, standalone requests are anonymous. Open workspaces ignore Basic credentials, while captures in local-account workspaces require a matching account username and an environment-scoped developer credential.

`To`, `From`, `Body` and `MessagingServiceSid` may each appear at most once across the form and query string, using that exact capitalization. Repeated or differently capitalized fields are rejected before a message or callback is created, even if repeated values agree. Multiple exact-case `MediaUrl` fields may be supplied in the form or query, with form values ordered first and a combined limit of ten. References are captured without being fetched. This query-string support is a local extension; query values may be recorded by clients or proxies. See [media query checks](docs/sprints/sms-media-query-verification.md).

The submitted body is captured unchanged after form decoding, including leading and trailing whitespace and line breaks; a message with no media must have a non-whitespace body. Up to ten HTTP(S) media URLs, each at most 8192 bytes, are stored in order with the message. The response reports their count as `num_media`; message lists show a count and authorized message details show the original URLs. URLs, including signed query parameters, are sensitive message data. They are displayed as text and are not fetched by the server or browser. The simulator does not validate media availability, type or size, or deliver files.

The media list and JSON detail endpoints expose each stored reference with a stable local `ME` identifier, the parent message ID and capture time. `content_type` is null because no media bytes are fetched; raw JSON adds `source_url` containing the original sensitive reference. For new simulated incoming captures it also adds `declared_content_type`, the user-supplied, unverified type for that reference. Some SDKs discard these extra fields, so use the inbox or raw JSON to inspect them. The IDs are derived from the message and reference position and persist while the capture is unchanged. List pagination supports `Page` and `PageSize`. `DateCreated` filters by the UTC day of the local capture, while `DateCreated>` and `DateCreated<` select on or after, and on or before, UTC midnight respectively; a `DateCreated` value may also start with `>=` or `<=`. RFC 3339 timestamps are reduced to their UTC date. Each date filter is limited to 64 bytes, including any comparison prefix. All references in a capture share the same date. Filtered pagination links preserve the filters; unsupported filters and tokens return 400. Reading the same media path without `.json` returns 501 because file content is not stored, and individual media deletion is unsupported. Deleting the parent removes access to its references. These endpoints use the same account and environment permissions as the parent message and are labeled as simulations; they do not make outbound requests or redirects.

The SMS API accepts valid UTF-8 bodies of up to 1,600 Unicode scalar values. Longer bodies return HTTP 400 with code `21617` before capture or callback creation. This local count treats combining characters separately and supplementary characters as one; exact provider counting has not been verified. See [body-limit checks](docs/sprints/twilio-body-limit-verification.md).

The SMS API retains captured bodies and addresses. It accepts omitted retention options or explicit `ContentRetention=retain` and `AddressRetention=retain`; it rejects `discard` or `obfuscate` before capture because automatic redaction is not implemented. This does not redact earlier captures or backups. See [retention-option checks](docs/sprints/twilio-retention-validation.md).

SMS requests may specify `ValidityPeriod` from 1 to 36,000 whole seconds in the URL-encoded form or query. The local outgoing queue can simulate handoff or expiry; expiry reports `failed` with code `30036` and no sent time. Workspace administrators can configure an independent simulated hold and optional default validity for each environment under SMS settings. Standalone operators can set `--sms-queue-hold` (`MP_SMS_QUEUE_HOLD`, a duration up to `10h`) and `--sms-default-validity` (`MP_SMS_DEFAULT_VALIDITY`, seconds from 0 to 36,000). Both default to zero; with no validity option or local default, existing behavior remains unchanged. Settings apply to new captures only. Unsupported nonempty body formats are rejected; use URL-encoded form data. See the [local queue workflow](docs/sprints/sms-validity-queue-workflow.md).

For text-only SMS, `SmartEncoded=true` applies a local character-substitution map before capture. The returned and captured body contains the transformed text, and its segment estimate uses that text; the original is not stored separately. Omit the option or set it to `false` to preserve the submitted body. Explicit smart encoding with `MediaUrl` or `SendAsMms=true`, an empty transformed body, or a body exceeding 1,600 Unicode scalar values before or after conversion is rejected. The response is labeled as a simulation. Service-level defaults, actual carrier behavior and the reference service's response body are not simulated. See [smart-encoding checks](docs/sprints/sms-smart-encoding-verification.md).

`SendAsMms=true` captures a locally simulated MMS with or without media, and the SMS inbox identifies the requested mode. An immediate request with a sender has a simulated estimate of one segment; scheduled and sender-less service requests return zero until their simulated send. Delivered callbacks include `SentAs=MMS`, which is included in their signature when signing is enabled. DevLab does not send or bill a carrier message, assess regional support, or simulate a carrier fallback to SMS. See [forced-MMS workflow](docs/sprints/sms-forced-mms-workflow.md).

A `MessagingServiceSid` must have the documented `MG` and 32 hexadecimal character format. It is retained with the message. When no `From` is supplied, the response has a null `from` and an initial `accepted` status; the inbox says the sender was not selected. With an explicit sender, the initial status is `queued`. The simulator does not choose a sender or verify the service, its sender pool, or membership of an explicit sender. Content Templates are not implemented: nonempty `ContentSid` or `ContentVariables` fields return HTTP 400. Other Twilio operations and optional fields require separate verification.

When a captured SMS includes a service ID, simulated status callbacks include the same `MessagingServiceSid`; when signing is configured, the callback signature covers it. This also applies to scheduled releases, cancellations and manually requested status scenarios. Callbacks without a service ID omit the field. Previously queued callbacks retain their original payload and can therefore omit it. See [service callback checks](docs/sprints/sms-callback-service-verification.md).

To schedule a local SMS simulation, include `MessagingServiceSid`, `ScheduleType=fixed` and an RFC 3339 `SendAt` 15 minutes to 35 days in the future when creating a message. In local-account mode `SendAt` must also be before the developer service token expires; those tokens last at most 24 hours. An invalid or impossible schedule is rejected before capture. The response is `scheduled` with a message SID, no send time and zero segments. The inbox and message detail show the scheduled state and time. To cancel before it is due, POST `Status=canceled` to the individual-message endpoint using the same account and an authorized writer. Late, repeated and non-scheduled cancellations return an error.

At the due time a durable worker rechecks the originating credential, environment and ownership before releasing the simulated capture. Restart resumes pending work; deletion or retention removes it. A canceled or authorization-stopped message does not release. The capture/OTP notification occurs only after release and is best effort, so a crash can lose that notification. Scheduled results and status callbacks are simulations; no carrier message is sent. The pending-work limit is 100 across the instance. See [scheduling checks and recovery limits](docs/sprints/sms-scheduling-assessment.md).

If requested, a scheduled callback is held until release, or a separate `canceled` callback is sent after cancellation. In project workspaces the existing approved-receiver policy and durable queue apply; without a policy the message is accepted but its callback is disabled. Standalone mode uses its existing configured callback destination and makes one attempt per event. Both paths can repeat an event after an interrupted, uncertain attempt; an in-flight request cannot be recalled.

New Twilio captures receive an `SM` SMS or `MM` MMS ID followed by 32 hexadecimal characters. Older captures keep their original IDs and remain retrievable. Search the SMS inbox using the ID returned by your application; the selected message also displays it. A fetch requires the same account ID used to create the capture. In local-account workspaces, a viewer or developer service credential can fetch only messages in its environment; open workspaces use their selected capture environment. A fetched response is marked `Cache-Control: no-store` and `X-MIM-DevLab-Simulation: true`.

The individual-message `DELETE` removes the local capture for the same account and selected environment. Local-account workspaces require an active developer credential; open and standalone workspaces follow their configured access rules. A successful request returns HTTP 204 with no body, while a missing, already deleted or differently scoped capture returns 404. Deletion also removes the capture's stored correlation and scoped callback records. A callback already in flight, an external receiver, and existing backups are outside that deletion. This operation does not affect a real messaging account. See [local deletion checks](docs/sprints/twilio-delete-verification.md).

To clear a captured SMS body while retaining the record, POST `Body=` as form data to its individual-message endpoint using the same account and a developer credential where configured. The response, later fetches and lists contain an empty body and retain the original local segment estimate. Other update fields, apart from scheduled-message cancellation, are not supported. For simulated incoming messages, the update also removes pending local callback work and marks a pending or running callback report as stopped. A callback already in flight, existing backups, browser state and copies already delivered elsewhere can still contain the original body. See [local update checks](docs/sprints/sms-redaction-verification.md).

To test recipient-action feedback, send `ProvideFeedback=true` when creating an SMS and later POST `Outcome=confirmed` to its feedback endpoint. The capture shows whether confirmation is still awaited or was reported by the application; this does not verify delivery or a person's action. Confirmation requires the same account and environment and an active developer credential where configured. Repeating it returns the original confirmation time. Non-opted-in or missing messages return 404. See the [local feedback workflow](docs/sprints/sms-feedback-workflow.md).

The SMS detail view also offers **Clear message body**, retaining the capture and its original segment estimate. In project workspaces, the action requires message-writing access. Native API clients can use `DELETE /api/v1/environments/{env}/sms/{record}/body`, or `DELETE /api/v1/sms/message/{id}/body` in standalone mode. The same limitations on previously saved or delivered copies apply.

The collection `GET` lists captured messages for the requested account and the selected environment, using the same viewer/developer access as a fetch. `From` and `To` are optional exact filters. `DateSent` accepts a UTC date or an ISO timestamp for that UTC day, optionally prefixed with `>=` or `<=`. `DateSent>` and `DateSent<` select on-or-after and on-or-before days and can be combined. Each date filter is limited to 64 bytes, including any comparison prefix. These filters use the simulated send time described below and exclude messages whose simulated `date_sent` is null; they do not establish real delivery. URL-encode comparison characters. `PageSize` defaults to 50 and accepts 1–1,000; follow each nonempty `next_page_uri` for forward pages, including when a bounded date scan returns an empty page. The opaque `PageToken` is tied to the account, environment and filters, but is not an authorization credential. The list is ordered by local capture time, newest first, and pages are not a snapshot: captures and simulated status may change between requests. Previous-page links are not supported; unsupported or repeated parameters return HTTP 400. Filter values appear in the URL and may be recorded by clients or proxies.

Each page is limited to approximately 2 MiB of stored message data before JSON encoding and can contain fewer items than requested even when another page exists. A single capture larger than that budget returns HTTP 413 for the page; it remains available through the existing individual-message workflow. A list returns message bodies and media counts, but not the media URLs. Access and the returned records' account and environment ownership are rechecked before the response; changes after the relevant check can still affect what is returned. This is a local simulation, not a delivery history. See [SMS list verification](docs/sprints/twilio-list-verification.md) for the tested subset and limits.

The fetch status is a **time-based simulation**, not a record of delivery or callback success. It follows the configured magic-number scenario using the capture time and current `MP_TWILIO_CALLBACK_DELAY`: an explicit sender starts at `queued`, while an immediate service request without a sender stays `accepted` for one interval before `queued`. Scheduled messages remain `scheduled` until their durable release, then use the release time for that progression. Later states advance at each interval. With the default zero delay, a released or immediate capture immediately returns the scenario's terminal state, even if callbacks are disabled or still pending. Callback retries, the scoped callback delay cap and configuration changes can make callback timing differ from the fetched scenario. Changing the delay later also changes status calculations for existing captures. Sender selection and carrier delivery do not occur.

Fetch and list responses include a simulated `date_sent` for outgoing captures once their scenario reaches `sent`, `delivered` or `undelivered`; it is `null` before that, for a simulated failure before sending, and for incoming captures. It is calculated from the capture or scheduled-release time and current delay, so changing the delay can change this timestamp for an existing capture. It does not prove a carrier send or callback delivery.

This is a local simulation, not a carrier: for text-only captures, `num_segments` is an estimate in create, fetch and list responses. It uses the GSM-7 default and extension alphabets or Unicode UTF-16 units, including concatenated-message limits. Carrier-specific encoding and national shift tables are not simulated, and the estimate is not a billing result. Scheduled messages and sender-less Messaging Service messages show zero until their simulated send; the simulator does not actually select a sender. Other media captures retain a `"1"` placeholder. `price` and `price_unit` are `null` because billing is unavailable; clients that used the previous `"0"` and `"USD"` placeholders must handle null values. See [pricing checks](docs/sprints/sms-unavailable-pricing-verification.md), [segment checks](docs/sprints/sms-segment-estimate-verification.md), [media capture verification](docs/sprints/twilio-media-verification.md) and [Messaging Service checks](docs/sprints/twilio-messaging-service-verification.md) for tested clients and limits.

### SMS capture with destination arrays

This endpoint accepts a JSON request in both open and local-account project workspaces. For a compatible client using runtime settings, set `SMS_DRIVER=oursms`, `SMS_BASE_URL` to the DevLab SMS listener followed by `/msgs/sms`, and `SMS_SRC` to a test sender. For example, use `SMS_BASE_URL=http://127.0.0.1:8201/msgs/sms` when the application can reach the listener on its own loopback interface. Reload the application's configuration and workers as needed; the tested client did not require a source change.

In local-account mode, set `SMS_TOKEN` to an environment-scoped **developer** service credential. In an open workspace, the adapter does not check a token; use an empty or synthetic test value if the application requires one. An HTTP client can select an environment with `X-DevLab-Environment`. For a client that does not send that header, set `MP_OPEN_CAPTURE_ENVIRONMENT` on DevLab to the intended environment ID and restart DevLab; without it, captures go to the default environment. This setting also changes the default for SMTP and HTTP captures that do not select an environment.

The request contains `src`, `dests` (an array), `body`, and optional integer `priority`. The adapter captures one SMS per destination in one atomic batch and returns HTTP 202 with an accepted count. The priority is accepted but does not simulate delivery. Requests are limited to 1 MiB and 100 destinations, with source and destination values up to 128 UTF-8 bytes. Repeated accepted requests produce new captures: a retry after an ambiguous network failure can create duplicates because the observed client sends no idempotency key. The adapter does not forward SMS or issue delivery callbacks, and this is not a claim of full OurSMS API compatibility.

The listener binds to loopback by default. In local-account mode, remote credentials require a trusted TLS-terminating proxy unless insecure HTTP was explicitly enabled. The proxy must connect to the adapter over loopback; in a container deployment this can be a sidecar sharing the DevLab network namespace. Forwarded headers alone do not make a plaintext remote request trusted. Configure `MP_OURSMS_BIND_ADDR` only when the deployment needs a different bind address. The [local-account verification](docs/sprints/senaei-sms-verification.md) and [open-workspace verification](docs/sprints/senaei-open-sms-verification.md) use an inspected client with nonmatching local dependencies; deployed integration remains to be verified separately.

### SMS capture with comma-separated destinations

This request format uses JSON fields `msg`, comma-separated `numbers`, and `username`, with `X-API-Key` authentication. In an open or local-account project workspace, a compatible client can use runtime `SMS_DRIVER=mim` and `SMS_BASE_URL` pointing to the same SMS listener followed by `/msgs/mim`. For example, use `http://127.0.0.1:8201/msgs/mim` when the application can reach that loopback listener. Reload configuration caches and restart workers as needed.

In local-account mode, set `SMS_TOKEN` to an environment-scoped developer service credential. In open mode, the token is not checked; use an empty or synthetic value if the client requires one. These clients do not select an environment header. Set `MP_OPEN_CAPTURE_ENVIRONMENT` and restart DevLab to change their default environment in open mode; the same default also affects SMTP and other HTTP captures without an environment header. The listener and TLS guidance above also applies here.

DevLab ignores `username`, records no sender because this format supplies none, and captures one message per destination atomically. It returns HTTP 202 with an accepted count, accepts up to 100 destinations and a 1 MiB request, and does not send SMS or issue callbacks. Repeated requests create new captures, so retries after an ambiguous response can produce duplicates. The [local client checks](docs/sprints/mim-sms-client-verification.md) used synthetic data and nonmatching local dependencies; a deployed application remains unverified.

### SMS status callbacks

In standalone mode, when `MP_TWILIO_WEBHOOK_URL` is set (or a per-request `StatusCallback` form field is provided), MIM DevLab replays its simulated **status progression** to that URL. Project workspaces require the separate opt-in policy described below.

```
queued → sent → delivered
```

The `POST /Messages.json` response reports `"status": "scheduled"` for a future request, `"queued"` for an immediate request when a sender is provided and `"accepted"` for an immediate Messaging Service request without one. Callback statuses are simulated; they do not confirm delivery or choose a sender, and a callback for a request without `From` keeps that field empty.

Each callback body is `application/x-www-form-urlencoded`:

| Field | Notes |
|---|---|
| `MessageSid` / `SmsSid` | Stable across the whole progression |
| `MessageStatus` / `SmsStatus` | `queued`, `sent`, `delivered`, `undelivered`, `failed`, `canceled` |
| `To`, `From` | As submitted |
| `AccountSid` | From the request path |
| `ApiVersion` | `2010-04-01` |
| `ErrorCode`, `ErrorMessage` | Present only on `failed` / `undelivered` |

In standalone mode, when `MP_TWILIO_AUTH_TOKEN` is set, callbacks carry an `X-Twilio-Signature` HMAC-SHA1 header so your handler can validate it with a Twilio SDK.

**Standalone priority**: the `StatusCallback` field in the send request takes precedence over the global `MP_TWILIO_WEBHOOK_URL`.

Set `--twilio-callback-delay` (`MP_TWILIO_CALLBACK_DELAY`, e.g. `750ms`) to space the callbacks out and set the interval used by fetched simulated statuses. The default is `0` — the callback states still arrive in order, just without the wall-clock gap. Standalone callback logs report the event and response status without recording the destination URL or recipient address.

#### Scoped Twilio callbacks

Project workspaces can opt in to simulated status callbacks under **Settings → Integration → SMS status receivers**. A workspace administrator can approve exact receiver URLs and their IP ranges separately for each environment. Saving does not contact receivers, and changes take effect without another restart. In an open workspace, settings are available without sign-in. Without a policy file or saved status policy, scoped messages are captured as before and a submitted `StatusCallback` is ignored. A saved empty policy denies requested callbacks. The standalone `MP_TWILIO_WEBHOOK_URL` is not a default for project workspaces. Incoming SMS, email events and webhook replay use separate policies. Other SMS adapters do not issue these callbacks.

Application-owned callback lookup is not supported. A nonempty `ApplicationSid` therefore requires an explicit `StatusCallback`; otherwise the request is rejected before capture. When both are supplied, the explicit callback takes precedence and follows the existing receiver policy, which may leave callbacks disabled when no policy is configured. See [application callback checks](docs/sprints/sms-application-callback-validation.md).

Alternatively, a server operator can create a separate policy file readable by DevLab, replace the environment ID and destination with the test environment and application receiver, then set `MP_SCOPED_CALLBACK_POLICY_FILE` (or `--scoped-callback-policy-file`) to its path. An operator file takes precedence over saved settings and makes the Settings list read-only:

```json
{
  "targets": [
    {
      "environment_id": "replace-with-environment-id",
      "url": "http://127.0.0.1:9000/twilio/status",
      "allowed_ips": ["127.0.0.1/32"]
    }
  ]
}
```

The application's Twilio request must include that exact URL in `StatusCallback`. The URL is resolved from the DevLab process or container, so its loopback address refers to that network namespace. Multiple approved URLs can be listed per environment. The policy supports at most 100 targets and 32 CIDR ranges per target; protect the file from untrusted writes and update it atomically. URL credentials and fragments are rejected. All scoped callback policies reject duplicate or ambiguous case-variant JSON fields, invalid Unicode and unknown fields. A missing, malformed or oversized configured file prevents startup; if it later becomes unreadable or invalid, new callback requests fail closed.

Every resolved IP must match an approved CIDR. Loopback and private IPs require a range explicitly inside the corresponding local block; a broad public range does not authorize them. Link-local, multicast and selected special-purpose addresses are denied, even when included in a range. DNS results are checked and pinned to the actual connection, the policy and authorization are rechecked after resolution, redirects and proxy environment variables are not used, and HTTPS certificates use the system trust store. Network egress controls are still needed for organization-specific routes.

When a policy is enabled, an unapproved callback returns HTTP 403 without storing the message; unavailable policy or callback capacity returns 503 without storing it. With no `StatusCallback`, the message is captured without a callback. In local-account mode, the developer service credential used for the send signs callbacks; the receiver can validate `X-Twilio-Signature` with that same credential. In open-workspace mode callbacks are unsigned unless `MP_TWILIO_AUTH_TOKEN` is set as the signing key. That signature identifies the simulator, not the caller that submitted the message. HTTP is supported for local development but does not encrypt callback fields or credentials.

Callbacks include the submitted sender, recipient and account SID, but not the message body. The capture and its pending callback sequence are committed together in the workspace SQLite database. The queue retains the destination URL, callback fields and event-specific signatures; protect the database and backups as sensitive data. It does not add the sending service credential to those fields, although user-supplied values can themselves contain sensitive data. A restart resumes pending work; after an unclean stop, recovery can wait for the 30-second worker lease to expire. The worker checks for ready work approximately once a second.

The database holds at most 16 pending sequences across status callbacks and simulated incoming SMS, and each process uses at most 16 workers with a shared rate of 20 attempts per second and a burst of 20. Each state has at most two recorded attempts during uninterrupted execution, a three-second attempt timeout, a 64 KiB response-header limit and a 150 ms retry delay for network errors, HTTP 429 or 5xx. A failed state stops the sequence. If the outcome was not recorded, such as after a crash or a database error, the same signed event can be sent again; repeated interruptions can produce additional attempts and duplicate notifications. A temporary authorization or progress-storage failure leaves work queued for retry. Scoped callback delays are capped at 10 seconds between states. Requests carry `X-MIM-DevLab-Simulation: true`.

The current policy, environment, capture ownership, service credential and worker lease are checked before each attempt and again around connection setup. Removing the policy or revoking access stops pending delivery; it cannot recall a request already in flight. An accepted capture is not proof that a callback reached the receiver. The queue has been tested in a single local instance; multi-instance operation is not established.

For a selected SMS, **Callback activity** shows recorded attempt outcomes and HTTP response codes. The same information is available to authorized readers at `GET /api/v1/environments/{environment}/sms/{record}/callback` with `Cache-Control: no-store`. A completed sequence means the receiver returned a successful HTTP response for each recorded event; it does not confirm SMS delivery or the receiver's later processing. Reports are stored with the SMS and removed when it is deleted. They contain no callback URL, message body, phone number or credential. Existing messages and messages without a requested and enabled callback may have no report. Reports left pending or running by an older version lack a durable sequence and cannot be resumed automatically.

To exercise another outcome for an existing outgoing capture, a project developer can choose **Simulate SMS status** and select an approved status receiver, account and scenario. For delivered or undelivered outcomes, an optional synthetic UTC receipt time can be included in the terminal callback. The request queues simulated callbacks without sending an SMS or changing the captured message's status. Callback activity retains the 20 most recent previous terminal sequences as well as the current one. An active sequence returns a conflict; after an uncertain response, check activity before trying again. The scoped workflow requires SQLite. See [SMS status simulation](docs/sprints/simulated-sms-status-workflow.md) and [receipt-time checks](docs/sprints/sms-delivery-receipt-simulation.md) for signing, retry, retention and API details.

#### Simulated incoming SMS

To test an application's incoming-message handler, a workspace administrator can approve an exact URL and its IP ranges under **Settings → Integration → Incoming SMS receivers**. The approval applies immediately to this environment and is separate from email and webhook replay approvals. Saving does not contact the receiver. In an open workspace, settings are available without sign-in. Alternatively, a server operator can set `MP_SCOPED_INBOUND_SMS_POLICY_FILE` or `--scoped-inbound-sms-policy-file` to a separate policy file:

```json
{
  "targets": [
    {
      "environment_id": "replace-with-environment-id",
      "url": "http://127.0.0.1:9000/incoming",
      "allowed_ips": ["127.0.0.1/32"]
    }
  ]
}
```

An operator file takes precedence over saved settings and makes that receiver list read-only. Managed receiver URLs and IP ranges are stored in the workspace database, which may contain sensitive query values; protect it and its backups. Managed settings are removed with their environment. The incoming policy is independent of the status-callback and email-event policies because it authorizes the receiver to obtain the message body. The same exact-URL, CIDR, DNS, redirect and TLS rules described above apply. A missing or invalid configured policy fails startup; an unavailable policy or full callback queue returns HTTP 503 without storing the simulation, and an unapproved destination returns HTTP 403. The receiver URL is resolved inside the DevLab process or container. A policy file can approve up to 100 targets, with up to 32 CIDR ranges per target.

Project developers can use **Simulate incoming SMS** in the SMS inbox, or call `POST /api/v1/environments/{environment}/sms/incoming` with an authorized session or developer service credential:

```json
{
  "from": "+15550001111",
  "to": "+15550002222",
  "body": "Synthetic reply",
  "account_id": "AC00000000000000000000000000000000",
  "callback_url": "http://127.0.0.1:9000/incoming",
  "media": [{"url": "https://example.test/sample.jpg", "content_type": "image/jpeg"}]
}
```

The API returns HTTP 202 with a generated `id` after the capture and pending callback commit together. That response means queued, not received. The inbox labels the record as simulated incoming SMS, and **Callback activity** shows whether the receiver accepted it. A manually entered simulation does not trigger a device OTP notification. Viewer access cannot create simulations.

The receiver gets one form-encoded event containing `MessageSid`, `SmsSid`, `SmsMessageSid`, `SmsStatus=received`, `AccountSid`, `From`, `To`, `Body`, `NumMedia` and an estimated `NumSegments`, plus `X-MIM-DevLab-Simulation: true`. Optional `media` entries add ordered `MediaUrl0`, `MediaContentType0`, and subsequent indexed pairs. A message can have text, media, or both. Supply up to 10 HTTP or HTTPS references, each at most 8192 bytes, with a bare declared MIME type of at most 255 bytes and no parameters. The incoming request JSON is limited to 32 KiB and its encoded callback to 24576 bytes, including text and all fields; exceeding either limit returns HTTP 400. Media messages report a simulated segment count of one. Text segment estimates use standard GSM-7 and Unicode limits, without carrier-specific encoding or national shift tables.

These are user-supplied references, not uploaded attachments or provider-hosted media. DevLab does not fetch the URLs or verify their availability, type or bytes; a receiver may choose to fetch them independently. Declared types are sent with the callback and retained in the matching SMS detail and media metadata as unverified declarations. Captures created before this upgrade cannot recover declarations that were not stored; their original URLs and pending callbacks remain unchanged. URLs and their query strings are stored with the capture and callback; protect the database and backups. Processing response instructions such as TwiML is not supported. The compatible message-fetch endpoint reports this capture as `inbound` and `received`.

If `MP_TWILIO_AUTH_TOKEN` is set, it signs simulated incoming callbacks in both workspace modes; the application's receiver must use that same key to validate the signature. This key is separate from the developer service credential. With no key, incoming callbacks are unsigned. The signing key is not added to the queue. The message body, destination and signature are stored in the workspace database until the associated capture and queued work are removed; protect the database and backups. HTTP is supported for development and does not encrypt these fields.

The shared bounded queue, retry, lease and at-least-once behavior described above also applies. The current incoming policy, environment and record ownership are rechecked before each attempt; a service credential used to create a simulation is rechecked as well. A human's permission is checked when the simulation is committed, and later sign-out does not cancel accepted work. Pending simulations stop if the workspace changes between open and local-account modes. The signature is fixed when the event is queued, so changing the receiver's signing key can cause pending events to be rejected. Deleting the captured record or withdrawing its destination approval stops pending attempts but cannot recall a request already in flight. A retry after an uncertain API response can create another simulation. [Local workflow evidence](docs/sprints/simulated-inbound-sms-workflow.md) records tested cases and remaining limits.

#### Magic numbers

Twilio reserves the `+1500555xxxx` range for test numbers. MIM DevLab honours the real ones and adds its own in the same range for the delivery-failure branches, which real Twilio has no way to trigger on demand.

**API rejections** (real Twilio behaviour) — the send returns HTTP 400 with a Twilio error code, nothing is stored, and no callback fires:

| Number | Field | Code | Meaning |
|---|---|---|---|
| `+15005550001` | `To` | 21211 | Not a valid phone number |
| `+15005550002` | `To` | 21612 | Not currently reachable via SMS |
| `+15005550003` | `To` | 21408 | Region not enabled for SMS |
| `+15005550004` | `To` | 21610 | Unsubscribed recipient |
| `+15005550009` | `To` | 21614 | Not a valid mobile number |
| `+15005550001` | `From` | 21212 | Not a valid sender |
| `+15005550007` | `From` | 21606 | Not an SMS-capable number on this account |
| `+15005550008` | `From` | 21611 | Sender queue full |

**Delivery failures** (MIM DevLab extension) — the send succeeds; the failure surfaces through the callback progression:

| `To` number | Progression | `ErrorCode` |
|---|---|---|
| `+15005550010` | `queued` → `failed` | 30008 (unknown error) |
| `+15005550011` | `queued` → `sent` → `undelivered` | 30003 (unreachable handset) |
| `+15005550012` | `queued` → `sent` → `undelivered` | 30005 (unknown handset) |
| `+15005550013` | `queued` → `sent` → `undelivered` | 30006 (landline / unreachable carrier) |
| `+15005550014` | `queued` → `sent` | — (carrier never confirms) |

## Webhook Capture

MIM DevLab runs a dedicated HTTP server (port 8300 by default) that accepts any incoming HTTP request on any path and method, stores it, and displays it in the **Webhooks** tab of the UI. This is useful for developing and testing outbound webhook delivery from your application without needing a public endpoint.

Point your webhook URL at the capture server:

```
http://localhost:8300/any/path/you/like
```

Requests using `POST`, `GET`, `PUT`, `PATCH`, `DELETE`, `HEAD` and ordinary `OPTIONS` are captured, including their method, path, query, headers, body and source IP. In a shared or open workspace, `Authorization`, `Cookie` and `Proxy-Authorization` are removed from new captures and excluded from existing capture details and scoped header search. Other headers can still contain sensitive values. Existing database files and backups may still contain previously captured credential headers until the affected captures are removed. Standalone legacy capture retains request headers. A CORS preflight is an `OPTIONS` request with both `Origin` and `Access-Control-Request-Method`; it receives a 204 response and is not captured. Other `OPTIONS` requests follow the same environment and credential rules as other captures.

The listener permits cross-origin capture requests from any origin. In local-account mode, the actual request still needs an environment-scoped developer bearer credential; preflights do not carry credentials. Browser clients can send the bearer header with `credentials: "omit"` and an explicitly supplied token. The listener does not support cross-origin cookie credentials. Use an isolated test credential and origin appropriate for the development environment.

In the project inbox, a selected webhook shows its method, path, query string, content type, body size, body and captured header values. Text previews are omitted when bytes are not valid UTF-8 or contain non-text control characters. **Download body** retrieves the original captured bytes as an attachment. The JSON detail includes `BodyIsUTF8`; webhook summaries include `SnippetIsUTF8`, which indicates whether the original snippet is valid UTF-8 and was preserved.

New listener captures also retain the request authority and the escaped path as parsed by the HTTP server. The details show the escaped path when it differs from the decoded path; the decoded path remains the one used for mock matching. Older captures omit these fields because the original values cannot be recovered. The authority is recorded separately, not added to captured headers. These fields can contain sensitive data. They do not change replay destinations, which remain controlled by the selected receiver and its policy.

Project webhook search includes these target fields. With SQLite, literal body text is searchable even after NUL bytes; ASCII letters match case-insensitively and other bytes match exactly. Literal `%`, `_` and `\` are not wildcards in project search. Searching for a query containing NUL or searching arbitrary binary sequences is not supported. With rqlite, bodies may be stored as encoded data and decoded-body search is not guaranteed. Standalone search retains its existing wildcard and snippet behavior.

The legacy mailbox's browser replay reads the original body for methods that permit a browser request body, including `OPTIONS`. It sends the selected method, body and content type to the entered URL; it does not replay the captured headers or query string automatically. Browsers cannot send a body with `GET` or `HEAD`, so replay is disabled for those captures when they contain a body. The default content security policy restricts browser replay connections to the application origin.

**Project webhook replay:** in **Settings → Integration**, select the project environment and open **Replay receivers**. A workspace administrator can add, edit or remove an exact receiver URL and its allowed IP ranges. Changes take effect for new replays immediately; saving does not contact the receiver. In an open workspace, settings are available without sign-in. The URL and ranges are stored in the workspace database, which may contain sensitive query values; protect it and its backups.

Alternatively, a server operator can configure `MP_SCOPED_WEBHOOK_REPLAY_POLICY_FILE` or `--scoped-webhook-replay-policy-file` with a separate receiver policy:

```json
{
  "targets": [
    {
      "environment_id": "your-test-environment-id",
      "url": "http://127.0.0.1:9000/webhook",
      "allowed_ips": ["127.0.0.1/32"]
    }
  ]
}
```

An operator policy takes precedence over saved settings and makes the Settings controls read-only. A configured invalid policy fails startup. Without an operator policy or saved receivers, replay is unavailable. Managed settings are removed when their environment is deleted; previously made backups remain unchanged.

Choose **Replay request** in the captured webhook, or send `POST /api/v1/environments/{environment}/webhooks/{record}/replay` with `{"url":"http://127.0.0.1:9000/webhook","include_headers":false}`. A developer session or environment-scoped developer credential is required in local-account mode; an open workspace does not require sign-in. The receiver URL must exactly match the environment's policy, including its path and query. The URL resolves from the DevLab process or container. HTTP and HTTPS are supported; HTTPS uses system trust roots.

Administrators can also use `GET` and `PUT /api/v1/environments/{environment}/webhook-replay-settings`. Incoming email, incoming SMS, SMS status and email events use the same request format at `/api/v1/environments/{environment}/incoming-email-receiver-settings`, `/api/v1/environments/{environment}/incoming-sms-receiver-settings`, `/api/v1/environments/{environment}/sms-status-receiver-settings` and `/api/v1/environments/{environment}/email-event-receiver-settings`; their approvals are independent. GET returns a `mode`, `revision` and, for managed settings, a `targets` array. PUT supplies the last revision and the complete target array, such as `{"revision":"0","targets":[{"url":"http://127.0.0.1:9000/webhook","allowed_ips":["127.0.0.1/32"]}]}`. Concurrent changes return 409; reload before retrying. Only workspace administrators can read or change these settings in local-account mode, and service credentials cannot manage them.

The receiver gets the captured method, original body bytes and content type, with `X-MIM-DevLab-Replay: true`. The original path and query are not added. Optional captured headers are sent only when selected; `Authorization`, `Cookie`, `Proxy-Authorization`, hop-by-hop headers, and headers named by `Connection` are excluded. Other headers can contain secrets. Captured `CONNECT` requests cannot be replayed because they do not preserve the approved URL's path. Redirects are returned as receiver status codes and are not followed; the receiver's response body and headers are not returned to the user.

A successful API call returns `{"status":202}` with the receiver's actual HTTP status, which may be a non-2xx response. Replay is immediate and is not automatically retried or queued. A timeout or lost response does not prove that the receiver missed the request; check it before retrying. A replay reads at most 10 MiB of body and 64 KiB of stored header JSON. Up to four replays can run concurrently per process, each with a 15-second deadline. Unapproved destinations return 403, oversized captures return 413, unsupported captures return 422, and unavailable policy or capacity returns 503. Destination approval, resolved IP ranges, identity and capture ownership are rechecked before the connection; an in-flight request cannot be recalled. See [local replay verification](docs/sprints/scoped-webhook-replay-verification.md).

In a project inbox, open a webhook and choose **Check a JSON value** to compare a field without contacting another service. Automation can send `POST /api/v1/environments/{environment}/webhooks/{record}/assert-json` with a JSON body such as `{"pointer":"/event/status","expected_json":"\"delivered\""}`. The pointer follows [JSON Pointer](https://www.rfc-editor.org/rfc/rfc6901); an empty pointer selects the whole body. The expected value is JSON text, so strings need quotes while numbers, booleans and `null` do not. Objects are compared without regard to member order, arrays retain order, and numbers are compared exactly without floating-point rounding.

The response is `{"matched":true,"reason":"match"}` or a 200 response with `matched:false` and reason `mismatch` or `missing`. Automation must inspect `matched`; HTTP 200 alone does not mean the assertion passed. The response does not echo the captured or expected value, and the result is not stored. Access and ownership are rechecked before the response. A bad request or expectation returns 400; a body that is not supported JSON returns 422. At most four webhook body and header checks run concurrently per process; saturation returns 503 with `Retry-After: 1`.

JSON checks accept a UTF-8 body of at most 1 MiB, an expected JSON value of at most 8 KiB, a pointer of at most 512 bytes, and a request envelope of at most 16 KiB. JSON is limited to 100,000 values and a nesting depth of 64 from the root. Duplicate object names, unmatched Unicode surrogates, numbers over 128 characters and exponents outside −1,000,000 to 1,000,000 are rejected. This is a value comparison, not JSON Schema validation.

To check a captured JSON body's structure, choose **Check a JSON schema**, or send `POST /api/v1/environments/{environment}/webhooks/{record}/assert-schema` with `{"schema_json":"{\"type\":\"object\",\"required\":[\"event\"]}"}`. A viewer may run the check in an authorized project environment. The result is `{"matched":true,"reason":"match"}` or `{"matched":false,"reason":"mismatch"}`; both use HTTP 200. Neither the schema nor captured values are returned, and no data is sent elsewhere.

This is a bounded subset of JSON Schema Draft 2020-12. It supports boolean schemas and `type`, `properties`, `required`, `items`, `additionalProperties`, scalar `enum` and `const`, numeric minimum/maximum/exclusive bounds and `multipleOf`, string length, array length, object property count, `title` and `description`. `$schema`, when supplied, must be `https://json-schema.org/draft/2020-12/schema`. Unsupported keywords, including references, patterns, `format`, and composition keywords, return HTTP 400 instead of being ignored. Remote resources are never loaded. It does not validate all JSON Schema documents.

The schema and request envelope are limited to 8 KiB and 16 KiB; the captured body is limited to 64 KiB. Both use at most 4,096 JSON nodes and 32 nesting levels; a schema may have at most 128 schema nodes and 64 names in each `required` list. Length, item and property-count limits must be integers from 0 through 65,536. Numbers have at most 64 significant digits and a normalized decimal exponent between -128 and 128 and are compared exactly. Duplicate keys, invalid Unicode and oversized or corrupted captured bodies are rejected. Four webhook body/header checks may run per process; excess requests return 503 and `Retry-After`. Cancellation is checked during parsing and before and after the bounded library validation; an in-progress library validation cannot itself be interrupted. Access is rechecked before returning the result. See [schema check verification](docs/sprints/webhook-schema-assertion-verification.md).

To check request headers, choose **Check a header** beneath the captured headers or send `POST /api/v1/environments/{environment}/webhooks/{record}/assert-header` with `{"name":"X-Trace-Id"}`. Add `"value":"example"` for an exact, case-sensitive value comparison; an empty string checks for an empty value. Header names ignore case and any one repeated value may match. For `Host`, a previously stored literal header takes precedence; otherwise the check compares the effective authority recorded by the HTTP server, which may come from the request target or HTTP/2 authority. Older captures without either return 422 because the original host is unknown. `Authorization`, `Cookie` and `Proxy-Authorization` are excluded from scoped checks. The result and access rules are the same as the JSON check. Malformed or unsupported captured headers return 422; request envelopes are limited to 8 KiB, names to 256 bytes, expected values to 2048 bytes and stored header JSON and authority to 8 MiB each.

To check a signature over a captured body, choose **Check a signature** or send `POST /api/v1/environments/{environment}/webhooks/{record}/assert-hmac` with `{"header":"X-Signature","secret":"test-secret","prefix":"sha256="}`. The check calculates HMAC-SHA256 over the exact captured bytes and compares one signature value; the optional prefix is literal. Hexadecimal is the default. Select Base64 in the inspector or add `"encoding":"base64"` to the request for standard, padded Base64 signatures. Noncanonical padding, unpadded values and the URL-safe alphabet do not match. Header names ignore case, but multiple signature values are rejected. The 200 response reports `match`, `mismatch`, or `missing`; inspect `matched`, not just the HTTP status. Corrupt or oversized capture storage and repeated signature values return 422; credential headers cannot be checked.

The secret is sent in the request body to DevLab for this explicit check; DevLab does not store or return it, and the form clears it after submission, when the encoding changes or when the selected capture changes. HTTP does not encrypt the request, and browser tools, proxies or backups outside this check may retain data. Requests are limited to 4 KiB, secrets to 1,024 UTF-8 bytes, prefixes to 128 bytes, header names to 256 bytes, captured bodies to 10 MiB and captured headers to 64 KiB. The check uses the shared four-slot webhook-check limit and rechecks project access before replying. Timestamped signature schemes, key rotation, asymmetric signatures and origin or replay verification are outside this check. See [signature-check evidence](docs/sprints/webhook-hmac-assertion-verification.md) and [Base64 extension checks](docs/sprints/webhook-hmac-base64-verification.md).

The capture server is enabled by default. Pass `--webhook ""` to disable it. (Setting `MP_WEBHOOK_BIND_ADDR=""` does not disable it — an empty environment variable is ignored and the default is used.)

### Project API mocks

In an open or local-account workspace, select a project environment and open **API mocks** beside **Captured data**. Create a rule with a method, request path, status, content type and response text. Point the application at the HTTP capture listener; a matching request is recorded as a webhook and receives the mock response with `X-MIM-DevLab-Mock: matched`. No request is forwarded to another service. Other requests receive the existing HTTP 200 capture response, and CORS preflights remain uncaptured HTTP 204 responses.

For example, in an open workspace replace `<environment-id>` with the ID shown under **Settings → Integration**:

```sh
curl -X POST 'http://localhost:8025/api/v1/environments/<environment-id>/mock-rules' \
  -H 'Content-Type: application/json' \
  -d '{"method":"GET","path":"/api/inventory","status":503,"content_type":"application/json","body":"{\"error\":\"temporarily unavailable\"}"}'
curl -i -H 'X-DevLab-Environment: <environment-id>' 'http://localhost:8300/api/inventory?test=1'
```

In local-account mode, use a project developer session or environment-scoped developer bearer credential for management and the developer credential for the capture request. Viewers can list rules but cannot change or invoke captures. The management API supports `GET` and `POST` on `/api/v1/environments/{env}/mock-rules`, and `PUT` and `DELETE` on `/api/v1/environments/{env}/mock-rules/{rule}`. The [API reference](server/apiv1/swagger-config.yml) describes the request and response fields.

This workflow matches the exact decoded path and method (GET, POST, PUT, PATCH, DELETE or HEAD); query parameters do not affect matching. Rules are unique by method and path within their environment, with up to 100 rules per environment. Status must be 200–599, response text must be UTF-8 and at most 4,096 bytes, and statuses 204, 205 and 304 require an empty body. HEAD never sends a response body. Rules can be edited and can include supported custom response headers. Dynamic bodies, delays, request-body matching and stateful scenarios are not yet implemented. Standalone legacy capture has no project mock rules. See the [workflow and verification](docs/sprints/http-mock-workflow.md) for the bounded local evidence.

To reuse rules, choose **Export fixture** in the source environment, then select that file and choose **Import fixture** in the destination. Viewers can export; developers and project administrators can import. A fixture is versioned JSON containing the rules and their configured response bodies and headers, without source rule IDs, timestamps, environment IDs or credentials. Response text and headers are user-provided and may contain sensitive data: use synthetic data and protect files appropriately before sharing. Captured requests are not included.

The same workflow is available to automation through `GET` and `POST /api/v1/environments/{env}/mock-rules/fixture`. An import adds all rules or none, never overwrites an existing method/path match, and returns 409 for a conflict or environment limit. Input is limited to 12 MiB and 100 rules; an environment can hold at most 100 rules in total. If an import response is lost, reload the destination rules before retrying. Fixture processing is limited to two concurrent operations per process; a busy response is HTTP 503 with `Retry-After: 1`.

### Webhook capture API

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/webhooks` | List captured requests (paginated) |
| GET | `/api/v1/webhooks/search` | Search captured requests |
| GET | `/api/v1/webhook/{id}` | Get a single captured request |
| DELETE | `/api/v1/webhook/{id}` | Delete a single captured request |
| DELETE | `/api/v1/webhooks` | Delete all captured requests |

## Optional email analysis

When an administrator enables the legacy analysis service, the standalone message view requires an explicit **Analyze email** action. Analysis sends the complete selected email, including attachments, to that service. The screen shows a safely formatted configured network address and notes that DevLab does not encrypt that network connection. It identifies a configured local socket or external service without displaying the socket path or external preset address; ask the administrator for the destination when it is hidden or unavailable. The displayed configuration is not a connectivity check and does not establish what the receiving service does with the data. Configured network hostnames and ports appear in the web UI configuration available to users of the legacy mailbox; do not put credentials in them.

The legacy `GET /api/v1/message/{id}/sa-check` API also starts analysis and sends the complete message without a separate web-interface action. It uses the existing mailbox access rules: local-account workspaces restrict legacy mailbox access to administrators, while standalone and open modes use their configured access. Keep this endpoint in mind when permitting application access. The [analysis verification](docs/sprints/explicit-email-analysis-verification.md) records the tested scope and remaining disclosure limitation.

## Validate email API requests

Add `X-DevLab-Validate-Only: true` to a supported request on the email API listener to validate its local request format without creating an inbox message, scheduled job or callback. This works with the multipart and prebuilt MIME endpoints, personalized JSON endpoint, and single, batch and template JSON endpoints described below. Successful responses include `X-MIM-DevLab-Validation-Only: true`; generated IDs are synthetic and cannot be searched in the inbox. A batch can still return individual validation errors in its results. Use `false` or omit the header for ordinary capture, provided no other validation-only option is set. Header values are `true` or `false`, ignoring case; invalid or repeated values are rejected.

The usual standalone, open-workspace and local-account authentication and environment rules apply. A validation request checks the supported local fields and MIME limits, including rendering a referenced local template. It does not verify a sender domain or recipient, check that storage or callback services are available, reserve queue capacity or prove external delivery. A future scheduled request is checked but not queued. Other unsupported fields can be ignored where the individual adapter documents that behavior. See [local validation checks](docs/sprints/email-validation-only-verification.md) for the tested scope.

## Check email address formats

Open **Check email addresses** in an environment or the standalone inbox and enter one address-header value per line. Names such as `Test User <user@example.test>` are supported. The local syntax check does not contact domains or send email, and it cannot establish that a mailbox exists or can receive mail. It uses [Go's email-header parser](https://pkg.go.dev/net/mail#ParseAddress); acceptance is not a guarantee that an SMTP server or provider will accept the address.

Clients can POST `{"addresses":["user@example.test","invalid@@example.test"]}` to `/api/v1/environments/{env}/email-address-check` or, in standalone mode, `/api/v1/email-address-check`. The response is `{"results":[true,false]}` in the same order. Requests support 1–100 strings, each at most 1,024 UTF-8 bytes, with a 128 KiB JSON body limit. Workspace requests require environment read access. Input and results are not stored by this check or echoed by the API.

## Email API with multipart requests

The email API listener captures a supported subset of [Mailgun's multipart send API](https://documentation.mailgun.com/docs/mailgun/api-reference/send/mailgun/messages) at `POST /v3/<test-domain>/messages`. It stores the message locally and returns a Mailgun-shaped response with `X-MIM-DevLab-Simulation: true`; it does not send email or verify the domain. New captures retain the submitted DNS-style ASCII domain as source information; it does not select an environment.

The existing inbox and email API also support [local stored-email discovery and retrieval](docs/sprints/stored-email-retrieval-workflow.md). A capture ID identifies one retained message even when personalized messages share a MIME Message-ID. This is a bounded local simulation, not a claim of remote delivery or complete provider compatibility.

```bash
curl --user 'api:<developer-credential>' \
  --form 'from=Sender <sender@example.test>' \
  --form 'to=recipient@example.test' \
  --form 'subject=Local test' \
  --form 'text=Captured in MIM DevLab' \
  --form 'v:scenario=signup' \
  http://127.0.0.1:8100/v3/example.test/messages
```

The `/messages` endpoint accepts `from`, repeated or comma-separated `to`, `cc` and `bcc`, `h:Reply-To`, `subject`, `text`, `html`, `amp-html`, `v:<name>` application variables, repeated `o:tag` fields, and `attachment` or `inline` files. Variable names are nonempty and case-sensitive; duplicate names, invalid UTF-8 and controls are rejected. Each JSON-encoded name/value pair is limited to 950 bytes and the complete encoded object to 10 KiB. Variables are searchable in the capture's application metadata and visible in the original email's `X-Mailgun-Variables` header; they are also retained in database backups. Avoid putting secrets in them. For a prebuilt message, `POST /v3/<test-domain>/messages.mime` accepts repeated or comma-separated `to` envelope recipients, repeated `o:tag` fields, `v:<name>` fields, an optional `recipient-variables` field, and a `message` multipart field containing the MIME bytes, as a file or string. The prebuilt endpoint combines its form variables, custom headers and tags under the 16 KiB options limit. It requires a valid MIME From address and accepts other MIME headers and attachments. Without recipient variables, each request stores one message. Unsupported form fields return HTTP 400 before capture. Other tracking options, reserved `h:` form fields and most other Mailgun APIs are not yet supported. The [Mailgun parity plan](docs/sprints/mailgun-parity-plan.md) tracks the larger local simulator.

`amp-html` is retained as a `text/x-amp-html` MIME alternative between the plain-text and HTML parts, including personalized and scheduled captures. When neither fallback is supplied, DevLab adds an empty plain-text fallback. The normal inbox preview shows the plain-text or HTML fallback; use the raw message source to inspect the base64-encoded AMP part. DevLab does not render or validate AMP, fetch its resources, or establish how an email client will display it. The AMP value is literal except for supported recipient-variable substitution; template-model variables apply to the saved template, not this field. See [AMP capture checks](docs/sprints/multipart-amp-verification.md).

Both multipart formats accept one each of `o:tracking`, `o:tracking-opens` and `o:tracking-clicks`. Values `yes`, `no`, `true` and `false` are supported; the overall and click options also accept `htmlonly`. DevLab records the overall request and individual settings in the same capture detail used by JSON email clients. An overall on/off setting supplies omitted individual settings; an `htmlonly` overall setting supplies an omitted link setting. Explicit individual settings remain visible alongside the overall request, without asserting external-provider precedence. Omitted options stay unspecified. The options survive personalized and scheduled captures. They do not add pixels, rewrite links, contact tracking services or establish real engagement.

Both multipart formats also accept one each of `o:require-tls`, `o:skip-verification` and `o:dkim`, with `yes`, `no`, `true` or `false` values. The message detail records these as **requested** settings; absent options remain unspecified. Duplicate or invalid form values are rejected before capture. For a prebuilt MIME message, a form value overrides only its matching supported `X-Mailgun-Require-TLS`, `X-Mailgun-Skip-Verification` or `X-Mailgun-Dkim` header; unrelated supported headers remain visible. Ambiguous remaining headers or a secondary-DKIM request make the security summary unavailable. This local precedence is not a claim about an external provider. Personalized and scheduled messages retain their own requested settings.

SMTP capture reads the same security headers without changing the raw message. These fields do not configure inbound TLS, verify a certificate, sign a message or prove delivery. A standalone automatic SMTP relay or forward rejects a message with these headers because it cannot enforce the requested per-message policy; a message explicitly marked for local test capture is still captured without automatic delivery. Manual release also blocks a captured message when these settings are requested or unavailable. Ordinary capture and releases without these settings keep their existing behavior. See [delivery-security verification](docs/sprints/email-delivery-security-verification.md).

SMTP captures also record the optional `X-Mailgun-Track`, `X-Mailgun-Track-Opens` and `X-Mailgun-Track-Clicks` headers in that same detail. The supported values are `yes`, `no` and `Pass`, plus `htmlonly` for clicks; `Pass` leaves that individual option unspecified even when an overall setting is present. Repeated or unsupported tracking headers do not reject the message: its detail reports that the request could not be interpreted, and the original headers remain available in the captured email. Existing captures are not backfilled. See [SMTP tracking checks](docs/sprints/smtp-tracking-verification.md).

SMTP also captures `X-PM-TrackOpens` (`true` or `false`) and `X-PM-TrackLinks` (`None`, `HtmlAndText`, `HtmlOnly` or `TextOnly`) in the same detail. If both supported header formats specify settings, the detail reports them as ambiguous instead of guessing precedence. These values describe the sender's request only; they do not add pixels, rewrite links or track recipients.

Prebuilt MIME uploads recognize the same tracking headers, including after recipient-variable personalization. If multipart tracking options are present, those form options take precedence as a set; the original headers remain in the capture. Invalid or excessive header settings are shown as unavailable when the headers are used. This is local DevLab behavior and does not imply identical external-provider HTTP handling. See [MIME header tracking checks](docs/sprints/mime-header-tracking-verification.md).

Both multipart endpoints accept one `o:testmode` field with `yes`, `true` or `no`. All three use the same local capture and scheduling behavior because DevLab does not deliver email. The option is not saved as a separate capture property and does not produce a provider-specific test-mode event or status 650. Configured simulated event receivers and standalone post-capture callbacks still follow their existing settings and may receive data. For validation without a capture, use `X-DevLab-Validate-Only: true`. Invalid or repeated test-mode fields return HTTP 400. See [test-mode verification](docs/sprints/mailgun-capture-verification.md#test-mode-option-follow-up).

For SMTP, `X-Mailgun-Drop-Message: yes` keeps the capture but skips automatic standalone relay and forwarding. When automatic forwarding or relay is configured, malformed or repeated values are rejected before an automatic SMTP connection; `no`, `pass` and an absent header keep the existing routing behavior. HTTP callbacks and an explicit later manual release remain separate. See [SMTP test-mode checks](docs/sprints/smtp-test-mode-verification.md).

Both multipart endpoints accept `o:deliverytime` to schedule a **local capture**, using an RFC email date with a numeric time-zone offset or UT, UTC or GMT. Omitted or past times capture immediately; a future time may be at most seven days away. For example, add `--form-string "o:deliverytime=$RFC_DATE"` to the request above after setting `RFC_DATE` to a valid future date. Invalid or repeated dates return HTTP 400. A future request returns `X-MIM-DevLab-Scheduled-ID`; it is not delivered to a real recipient.

Open **Scheduled emails** in an environment or the standalone inbox to inspect pending work and its local due time. Readers can list the queue; developers can cancel a pending batch. The corresponding project API is `GET /api/v1/environments/{env}/scheduled-emails` and `DELETE /api/v1/environments/{env}/scheduled-emails/{id}`; standalone mode uses `/api/v1/scheduled-emails` and the same `/{id}` suffix. A missing or already captured item returns 404. Pending payloads are stored in the database and backups, including message contents and attachments. Each environment is limited to 100 pending batches and 128 MiB of encoded queue data; a full queue returns HTTP 429. Expanded messages remain subject to the existing batch limits.

The queue commits each scheduled batch to the inbox atomically and retries failed captures after a delay. Pending work survives a restart, so an unavailable instance may capture later than requested. Accepted work remains queued after its original service credential is revoked; cancel it explicitly if needed. A retry after an uncertain submission can create another scheduled batch because requests are not idempotent. Normal standalone post-capture callbacks, if configured, still run when a capture succeeds. Other provider scheduling formats remain unsupported. See the [scheduled capture workflow](docs/sprints/scheduled-email-workflow.md) for its tested scope and limits.

In open and local-account workspaces, `/messages` also accepts a `template` field to render a saved template in the selected environment. It resolves an exact application reference first, or otherwise a unique exact template name. A missing or ambiguous name fails before capture; the request domain does not select the template's environment. Supply a JSON object in `t:variables`; these values override `v:` values with the same top-level name when rendering. Template-only variables are not copied into capture metadata or raw headers, but rendered content is stored in the message and backups. The shared renderer and its limits are described under Email templates below. When template fields are used, `t:`, `v:`, custom-header and tag options share a 16 KiB budget. Standalone mode has no project templates.

An explicitly supplied subject overrides the saved subject. Nonempty `text` or `html` fields override their corresponding rendered bodies. These fields are literal unless recipient variables are supplied. `t:text=yes` creates plain text from HTML when no text is available; `t:text=no` leaves it unchanged. This local conversion does not retrieve linked resources and is limited to 256 KiB of HTML and 1,000 opening elements; the combined subject and bodies remain limited to 1 MiB per capture. Optional `t:version` selects a retained DevLab version by its positive decimal revision number; omitting it uses the current version. Provider version tags are not supported. See [multipart template verification](docs/sprints/multipart-template-workflow.md) and [version selection checks](docs/sprints/template-version-send-workflow.md).

```bash
curl --user 'api:<developer-credential>' \
  --form-string 'from=Sender <sender@example.test>' \
  --form-string 'to=recipient@example.test' \
  --form-string 'template=welcome-v1' \
  --form-string 't:variables={"name":"Example"}' \
  --form-string 't:text=yes' \
  http://127.0.0.1:8100/v3/example.test/messages
```

To create an individual capture for each To recipient, supply `recipient-variables` as a JSON object keyed by plain recipient email address. Each value must be an object; `%recipient.key%` expands the corresponding value in the subject, text, HTML, custom headers, `v:` metadata, To display name, and sender, Cc, Bcc and Reply-To addresses. An address must be valid before and after expansion; the selected To email itself remains unchanged. `%recipient%`, `%recipient_email%` and `%recipient_name%` represent the current To address, address alone and display name. Expansion is literal and occurs once: HTML values are not automatically escaped, even when used with saved templates, and replacement values are not interpreted again. Strings remain strings, JSON numbers and booleans retain their JSON spelling, null becomes empty, and objects or arrays become compact JSON. A referenced missing value rejects the entire request. Unused recipient data is not added to the capture or raw MIME.

The recipient map can be empty for a static individual batch. Each map key must match a To address, with exact local-part case and case-insensitive ASCII domain letters; duplicate or ambiguous keys are rejected. If `to` contains only `%recipient%`, the map supplies the To addresses. Cc and Bcc apply to each capture, with any recipient placeholders expanded using that To recipient's values. Bcc is kept as envelope metadata and omitted from raw MIME; Cc/Bcc do not create separate captures. Recipient-variable entries for Cc/Bcc are not supported. Without `recipient-variables`, multiple To addresses remain together in a single capture. One synthetic Message-ID identifies all captures from the same request. The map is limited to 1 MiB, the submitted recipient total to 1,000, and expanded captures to 32 MiB. Workspace batches commit atomically; standalone storage saves them one at a time, so a storage error can leave earlier captures. Inspect before retrying because requests are not idempotent. See [recipient-variable verification](docs/sprints/recipient-variables-workflow.md) for examples, limits and tested behavior.

Prebuilt MIME messages can supply recipient variables in the form field, one `X-Mailgun-Recipient-Variables` message header, or a top-level `multipart/mailgun-variables` container holding a base64 JSON part and an original `message/rfc822` part. Variables merge by recipient and key: the container overrides the inner message header, which overrides the form field. DevLab removes the private variable data from each capture, uses the form's To recipients for individual captures and preserves named files and multipart preambles and epilogues. Supported text and HTML parts can be personalized even when base64 or quoted-printable encoded; changed text is encoded as UTF-8. An envelope To address must not also appear as Cc or Bcc; Resent recipient fields, signed or encrypted multipart content, nested variable containers and the unverified `multipart/mailgun-recipient-variables` alias are unsupported. Malformed body encodings, ambiguous wrapper headers and unsafe expansions fail before storage. Header or body changes may invalidate existing signatures. See [container verification](docs/sprints/mime-variable-container-workflow.md) and [prebuilt-message verification](docs/sprints/mime-recipient-variables-workflow.md) for limits and failure behavior.

In project workspaces, a prebuilt MIME or SMTP message can select a saved HTML template using `X-Mailgun-Template-Name` and supply a JSON object in `X-Mailgun-Template-Variables`. Optional `X-Mailgun-Template-Version` selects a retained positive decimal DevLab revision; omitting it uses the current version. Those variables override the same keys in `X-Mailgun-Variables`; the combined model is limited to 16 KiB. The original subject and attachments remain, existing HTML parts are replaced with rendered HTML, and existing plain-text parts are replaced only when the template has text. No missing text part is generated. An HTML template and a non-attachment HTML part are required; unavailable versions, invalid or repeated template headers, and invalid variable data fail before capture. The template-only headers are removed from stored MIME, while ordinary application-variable headers remain. This workflow is unavailable in standalone mode, including standalone SMTP relay.

Recipient-variable batches use one saved template revision for all recipients and require every recipient to resolve the same template name. Recipient values placed in the template-variable JSON are processed before rendering, so normal HTML variable escaping applies. Literal `%recipient` substitutions written in template content remain literal and are not HTML-escaped. Scheduled captures retain the rendered content from submission time. SMTP API recipient expansion and its literal substitutions can also be used with MIME template headers. Substitutions in template model values are applied before rendering and are HTML-escaped in normal HTML variables; literal substitutions in template content are not HTML-escaped or recursively interpreted. An `X-Mailgun-Variables` header remains unchanged in stored MIME and application metadata even when its values are substituted for template rendering. This combined workflow is a local DevLab capability, not a claim about another service's support for the combined formats. See [MIME template checks](docs/sprints/mime-template-workflow.md).

For new prebuilt MIME and SMTP captures, repeated `X-Mailgun-Variables` JSON headers are also combined into the existing application metadata. Strings remain strings, numbers and booleans retain their JSON spelling, null becomes empty, and objects or arrays become compact JSON text. Metadata keys are case-sensitive. The total input across these headers is limited to 32 KiB and the combined displayed metadata to 10 KiB. Malformed, duplicate, conflicting or unrepresentable fields cause the metadata detail to show a warning with no partial metadata indexed; the email and original headers are retained. When MIME template headers are present, malformed or conflicting variables instead reject the request because they are needed for rendering. For personalized prebuilt messages, placeholders in JSON string values are expanded before JSON serialization; a malformed header requiring substitution is rejected. Rendered values remain visible in the captured message and backups. Existing captures are not backfilled. See [header metadata verification](docs/sprints/message-header-metadata-workflow.md).

SMTP and prebuilt MIME can also provide `X-SES-MESSAGE-TAGS: campaign=release, stage=qa`. These case-sensitive key/value pairs join the same application metadata and search, without contacting an external service. Malformed or conflicting values leave the email intact and mark the metadata unavailable; original headers remain in raw MIME. Local limits, recipient-specific substitutions and batch behavior are described in [message-tag header checks](docs/sprints/email-message-tag-metadata-workflow.md).

```bash
curl --user 'api:<developer-credential>' \
  --form-string 'from=Sender <sender@example.test>' \
  --form-string 'to=alice@example.test,bob@example.test' \
  --form-string 'subject=Hello %recipient.name%' \
  --form-string 'text=Your test ID is %recipient.id%' \
  --form-string 'recipient-variables={"alice@example.test":{"name":"Alice","id":1},"bob@example.test":{"name":"Bob","id":2}}' \
  http://127.0.0.1:8100/v3/example.test/messages
```

Both endpoints accept up to ten `o:tag` fields. Exact duplicate names collapse into one tag; different case remains distinct. Names use the existing DevLab tag limits of 1,000 Unicode code points and 4,000 UTF-8 bytes each, with 16,000 bytes in total. When tags are supplied, their form fields and other supported send options share a 16 KiB budget. Invalid fields return HTTP 400 before capture. Form tags are stored with the email and are not added to its raw MIME. DevLab's Unicode and case behavior and these limits are local choices; the reference service's documentation differs. See [multipart tag verification](docs/sprints/multipart-email-tags-verification.md) for evidence and limits.

Authorized users can inspect Bcc metadata; top-level `Bcc` and `Resent-Bcc` fields are removed from stored raw MIME. Envelope recipients absent from visible To/Cc and Resent-To/Cc headers are included in that metadata. Existing Message-ID values are retained and a missing ID is generated; in shared workspaces the HTTP correlation header overrides any MIME correlation header. These header changes mean that a pre-existing signature over the original MIME may no longer verify.

In local-account mode use HTTP Basic authentication with username `api` and an environment-scoped developer credential as the password. In open-workspace mode authentication is skipped; use `X-DevLab-Environment` or configure `MP_OPEN_CAPTURE_ENVIRONMENT` to select an environment. In standalone mode the Basic password is `MP_SENDGRID_API_KEY` when configured, and authentication is skipped when it is empty. HTTP credentials follow the transport rules under Shared access.

The existing listener settings `MP_SENDGRID_BIND_ADDR`, `--sendgrid`, `MP_CAPTURE_TLS_CERT` and `MP_CAPTURE_TLS_KEY` apply to both email APIs. For the tested Compass mailer use `EMAIL_TRANSPORT=mailgun`, `EMAIL_MAILGUN_HOST=<listener-host>`, `EMAIL_MAILGUN_DOMAIN=<test-domain>` and `EMAIL_MAILGUN_API_KEY=<credential>`. Its tested Mailgun transport uses HTTPS on port 443 and requires a trusted certificate; route that port to the listener. The selected factory was tested locally, not the full application deployment.

Requests are limited to 10 MiB, 1,000 submitted recipients, 2,100 form parts and 512 KiB of recipient address fields. The `/messages` endpoint permits up to 997 attachment and inline files, or 996 when an AMP part is present. Both generated and uploaded MIME are also subject to the existing email storage and 1,000-part MIME limits. A retry after an uncertain response can create a duplicate; no request idempotency is provided. In standalone mode the existing explicitly configured `MP_WEBHOOK_URL` and `MP_EMAIL_WEBHOOK_URL` callbacks also apply to these captures; they can make outbound HTTP requests. Project captures do not invoke those global callbacks.

## Copy a captured email locally

In a project inbox, users with write access can open an email and select **Create local copy**. Enter the new local envelope recipients, one per line. DevLab creates another capture in the same environment and displays its new envelope separately from the original To, Cc and Bcc information. The MIME content, attachments and Message-ID remain unchanged, so previous addresses or verification codes may still be present. No email, HTTP callback or Web Push is sent, and the copy does not satisfy the original test correlation. Retrying creates another capture; if the outcome is uncertain, check the inbox first.

The equivalent scoped API is `POST /api/v1/environments/{environment}/messages/{record}/copies` with JSON such as `{"recipients":["tester@example.test"]}`. A successful response has HTTP 201 and a new capture `id`. Recipients may contain comma-separated address lists; duplicates are removed. The request accepts at most 1,000 addresses and 512 KiB of address data, with a 1 MiB JSON body limit. The source and copied capture must fit the existing 32 MiB email batch budget. Copying is supported on SQLite; unsupported database backends return HTTP 503. The original record, current write access and source content are checked before the copy commits.

Applications using the stored-email API can also create a local copy with `POST /v3/domains/{domain}/messages/{storage_key}` and multipart `to` fields. Use the same domain and environment as the source and an active write credential where authentication is enabled. The response's Message-ID remains the original MIME Message-ID; the separate `X-MIM-DevLab-Capture-ID` header identifies the new capture. These operations simulate a local copy and do not establish remote provider delivery. See [local email copy checks](docs/sprints/stored-email-recapture-workflow.md).

## Email API with single and batch requests

The same email API listener accepts a selected subset of [Postmark's Email API](https://postmarkapp.com/developer/api/email-api): `POST /email` captures one message and `POST /email/batch` accepts up to 500. Responses are marked `X-MIM-DevLab-Simulation: true` and do not indicate real delivery or sender/domain verification. The batch response uses HTTP 200 for a valid batch envelope even when individual messages fail validation; check each ordered result's `ErrorCode`.

Supported JSON fields are `From`, `To`, `Cc`, `Bcc`, `ReplyTo`, `Subject`, `TextBody`, `HtmlBody`, `Headers`, `Tag`, `Metadata` and base64 `Attachments` (`Name`, `Content`, `ContentType`, optional ASCII `ContentID` with or without the `cid:` prefix). `From` is limited to 255 UTF-16 code units and `Subject` to 2,000; supplementary characters count as two units. Rendered templates also have the local rendering limits described below. `MessageStream` may be omitted, set to `outbound`, or set to an active stream configured in the selected workspace environment. `TrackOpens` accepts a boolean, and `TrackLinks` accepts `None`, `HtmlAndText`, `HtmlOnly` or `TextOnly`. These requests appear in the shared capture detail without inserting a tracking pixel or rewriting links. The selected template-send endpoints below use the same local inbox and stored templates. Reserved or repeated custom headers, ambiguous duplicate JSON fields and unpaired Unicode escapes are rejected. Authorized users can inspect Bcc, tags and application metadata, while generated raw MIME omits them.

For local capture, an unprefixed `ContentID` is retained on a regular attachment; the `cid:` form is treated as inline. See [attachment ID checks](docs/sprints/email-attachment-content-id.md).

A valid but unavailable or archived local `MessageStream` returns error `1235`; batch responses report the error for that item while retaining their original order. Standalone mode supports only `outbound`. See [email stream workflow](docs/sprints/email-stream-workflow.md) and the earlier [local stream error checks](docs/sprints/local-email-stream-errors.md).

Supported clients can list, create, edit, archive and restore local transactional streams through the email listener's `/message-streams` routes. They use the same environment settings and recipient lists as the workspace. This does not create a remote stream or send mail; broadcast and inbound stream types and automatic archive purging are not simulated. See [client stream management](docs/sprints/client-email-stream-management.md) for filters, limits and legacy archive-time behavior.

An optional `Tag` is stored with the capture and appears in the existing email tag controls. Both inboxes can filter by its exact name. Empty or null means no application tag. DevLab accepts up to 1,000 Unicode code points and 4,000 UTF-8 bytes; whitespace-only values and control characters are rejected. Names retain their exact case, including in the standalone mailbox. In standalone search, selecting a tag uses `tag-exact:"name"`, with the name encoded as a JSON string so quotes, backslashes and spaces remain literal. Invalid exact-tag expressions match no emails, including when used for bulk actions. The older `tag:` syntax retains its case-insensitive behavior. Search terms appear in the URL and may be recorded by browsers or proxies. Existing legacy tags are preserved during upgrade; a legacy rename or delete prefers an exact name and rejects an ambiguous case-insensitive match. Standalone legacy broadcasts and explicitly configured callbacks may include tags. See [application tag verification](docs/sprints/application-email-tags-verification.md) and [standalone search checks](docs/sprints/standalone-exact-tag-search-verification.md) for behavior and limits.

`Metadata` is an optional object with up to ten string values: names are nonempty and at most 20 Unicode characters, values at most 80, duplicate names ignoring case and control characters are rejected. The shared message detail shows it as **Application metadata**, and normal scoped search can find its names and values. This is captured application data, not an external provider event. Metadata is retained with the email; a client using an older version may not preserve it if it rewrites stored message metadata. See the [metadata workflow](docs/sprints/message-metadata-workflow.md) for tested limits and recovery behavior.

```bash
curl http://127.0.0.1:8100/email \
  -H 'Content-Type: application/json' \
  -H 'X-Postmark-Server-Token: <developer-credential>' \
  -d '{"From":"sender@example.test","To":"recipient@example.test","Subject":"Local test","TextBody":"Captured in MIM DevLab","Tag":"registration","Metadata":{"scenario":"registration"}}'
```

Local-account workspaces require an environment-scoped developer credential in `X-Postmark-Server-Token`. Open workspaces skip authentication and select the environment with `X-DevLab-Environment` or `MP_OPEN_CAPTURE_ENVIRONMENT`. In standalone mode, the token must match `MP_SENDGRID_API_KEY` if set; otherwise it is not checked. Repeated token headers and comma-merged test tokens are rejected in every mode. On the single and batch endpoints, `POSTMARK_API_TEST` requests validation only when permitted by these rules. It does not bypass a configured standalone key or local-account authentication, and it is rejected for template requests. For authenticated or template validation, use the normal credential with `X-DevLab-Validate-Only: true`. Point a supported client at the local listener; the tested Postmark Node SDK allows a custom host and HTTP or HTTPS in its client options.

Use the returned message ID with `GET /messages/outbound/{id}/details` or `GET /messages/outbound/{id}/dump` on the same listener to retrieve that adapter's captured email without marking it read. A viewer or developer credential may read its own environment; open and standalone selection follow the rules above. Details contain the captured bodies, recipients, attachment names, current metadata and a single current tag when one exists. The dump is raw MIME and does not contain Bcc addresses that were supplied separately. Results are labeled as simulations: `Sandboxed` is true and `Processed` means locally captured, not delivered. No delivery or engagement events are invented. The endpoints return 404 for missing or inaccessible captures, 409 for an ambiguous local ID, and 503 with `Retry-After` when the four concurrent read slots are busy. Access and ownership are rechecked before responding; changes after the final check cannot be recalled. Validation-only responses do not create a retrievable message. See [local read checks](docs/sprints/postmark-capture-verification.md#captured-message-read-follow-up).

`GET /messages/outbound` searches this adapter's captured messages in the same environment. `count` defaults to 100 and must be 1–500; `offset` defaults to zero and `count + offset` cannot exceed 10,000. Optional `recipient`, `fromemail` and `subject` filters use literal substring matching with ASCII case folding; `tag`, `messageStream` and one `metadata_<key>` filter match the current inbox tag, stream ID and metadata value exactly. Older captures without a recorded stream are treated as `outbound` by this adapter. `fromdate` and `todate` are inclusive filters accepting RFC 3339 timestamps, or dates/times without an offset in the America/New_York time zone; fractions may contain up to nine digits. New captures expose their local capture time as `ReceivedAt`, and both date filters and ordering use that time independently of `MP_USE_MESSAGE_DATES`. Older captures may lack a reliable capture time: their `ReceivedAt` is `null`, date-filtered searches exclude them, and unfiltered searches retain them ordered by their existing inbox timestamp. No historical timestamp is invented or backfilled. `status=sent` or `processed` selects local captures; `queued` returns no captures. Pages are not a snapshot across requests. The response includes recipients and attachment names but no bodies. A page larger than 32 MiB of stored message data returns 413; reduce `count` and retry. Searches share the four read slots and have a 15-second limit. Access and returned records' ownership are rechecked before responding. See [search checks](docs/sprints/postmark-capture-verification.md#captured-message-search-follow-up) and [timestamp behavior](docs/sprints/email-search-time-bounds.md).

For template sends, create a template in the environment's **Email templates** workspace and set its optional **Application reference** to the key or numeric ID used by the application. The reference is case-sensitive and unique within that environment. A text key starts with an ASCII letter and may contain letters, digits, dots, hyphens and underscores; a numeric ID is a positive canonical decimal integer at most `9223372036854775807`. The reference can be up to 128 bytes. An older template update that omits this field preserves it; an empty reference clears it. Other environments can reuse the same reference independently.

Each saved template also receives a persistent, JavaScript-safe numeric client ID in its environment. This ID is separate from the workspace's template ID and can differ from a numeric application reference. Existing numeric references continue to work. To prevent an old client ID from identifying a different template later, a newly assigned numeric application reference can conflict even if it is not currently in use: numbers below the environment's next client ID remain reserved, including numbers skipped during allocation or belonging to deleted templates. An unchanged existing reference and a template's own client ID remain valid. Choose another number or a symbolic reference if a new numeric reference conflicts. Restoring an older backup can restore an older ID counter and cannot preserve IDs issued after that backup.

In the environment's email templates editor, create a **layout** for reusable headers and footers, then select it on a standard template. Give each layout a symbolic application reference and include `{{{ @content }}}` exactly once in every layout body you provide. Layouts have no subject and cannot use another layout or be sent directly. A standard template uses at most one layout from the same environment. If a layout lacks a text or HTML part, the corresponding standard part remains unwrapped. Variables in both parts use the same test data; HTML is escaped once. A referenced layout cannot be deleted until its current templates are detached or deleted. The 100-template environment limit includes layouts.

Current sends and draft previews use the current layout. A saved template revision retains a snapshot of its layout at the time that revision was saved, even when the layout is later edited or deleted; select a saved version for its historical preview. Scheduled messages retain their already-rendered content. Layouts use the same local rendering limits and simulation boundary as other templates. See [layout workflow and verification](docs/sprints/email-template-layout-workflow.md).

On the email API listener, `GET /templates` lists the selected environment's templates, and `GET /templates/{id-or-alias}` returns a template by its numeric client ID, symbolic application reference or existing numeric application reference. A viewer or developer credential may read these templates; open workspaces use the environment selection above. The list defaults to `count=100&offset=0`, accepts counts from 1–500 and offsets from 0–10000, and sorts by client ID. Each response is a snapshot, but separate pages may change if templates are created, edited or deleted. `TemplateType` filters `Standard`, `Layout` or `All`, and `LayoutTemplate` filters by a layout's symbolic alias. The standalone mailbox has no project templates and returns 404 for these reads. See [client identity and read checks](docs/sprints/template-client-read-prerequisites.md) for details.

`POST /templates` (also `/templates/`) creates a template in the selected workspace using `Name`, `Subject`, `TextBody` and/or `HtmlBody`, with an optional `Alias`. Use `TemplateType: "Layout"` and a symbolic `Alias` to create a layout; use `LayoutTemplate` on a standard template to select that layout by alias. A layout must omit both `Subject` and `LayoutTemplate`, including empty or null values. A developer credential is required in local-account mode. Creation uses the same store and renderer as the template editor and returns the local numeric client ID. A failed or revoked write does not leave a partial template. Creation is not idempotent; after a lost response, inspect the alias before retrying. The standalone mailbox has no template store. See [creation checks](docs/sprints/template-client-create-verification.md).

`PUT /templates/{id-or-alias}` edits and `DELETE /templates/{id-or-alias}` deletes a template or layout in the same environment. As a local extension, PUT accepts a partial object: omitted fields are preserved, while null or an empty string clears `Alias` or `LayoutTemplate`; clearing a name, subject or body is subject to the shared template rules. A template's type cannot change. A layout must omit `Subject` and `LayoutTemplate` entirely. A layout in use cannot be deleted (422, error 1130); conflicting changes to the selected identifier or revision return 409 so the client can reload. After an alias rename, the old alias no longer resolves. A retry with an unchanged request and still-resolving identifier leaves the revision unchanged when the linked layout snapshot is also unchanged; an edited layout can cause a new snapshot and revision. Deleting a template removes its history but not captured messages. `validate` and `push` are reserved mutation paths: a template with either alias can still be edited or deleted by its numeric client ID. These operations are local simulation and do not modify an external account. See [lifecycle checks](docs/sprints/client-template-lifecycle-verification.md).

`POST /templates/validate` previews submitted content without saving or sending it. It accepts an optional `TestRenderModel` and returns per-field results and a suggested model. Simple variables receive placeholders for missing data; for layouts, sections, loops or conflicting paths the supplied model is preserved and `SuggestedTemplateModelComplete` is false. Supply representative data for those templates. Layout previews show `[Template @content goes here]` at the placeholder. This is a bounded local renderer, not a complete compatibility or deliverability check. See [validation checks](docs/sprints/template-client-validation-verification.md).

`POST /email/withTemplate` (also accepted with a trailing slash) captures one template message. `POST /email/batchWithTemplates` accepts an object containing a `Messages` array of up to 500 items and returns ordered per-item results. For example, after assigning `welcome-v1` to a local template:

```bash
curl http://127.0.0.1:8100/email/withTemplate \
  -H 'Content-Type: application/json' \
  -H 'X-Postmark-Server-Token: <developer-credential>' \
  -d '{"From":"sender@example.test","To":"recipient@example.test","TemplateAlias":"welcome-v1","TemplateModel":{"name":"Test user"}}'
```

Use a named `TemplateAlias` or a numeric `TemplateId`; a valid numeric ID takes precedence when both are supplied. A null ID is treated as absent, while an invalid non-null ID is rejected. `TemplateModel` is required and follows the shared renderer limits below. Subject and body overrides are rejected for these requests. The supported sender, recipient, reply-to, headers, attachment, tag and metadata fields follow the same local capture rules as ordinary email. Ambiguous case-insensitive duplicate JSON field names, including inside the model, are rejected. A missing template in the selected environment does not expose templates in other environments. This workflow requires a project workspace and local SQLite; the standalone mailbox does not support template sends.

By default, embedded CSS style blocks are inlined locally using the existing inliner. `InlineCss: false` preserves the authored HTML. Linked external stylesheets are not fetched. Documents containing a style block are limited to 256 KiB, 1,000 start tags, 16 KiB of embedded style text and a combined 128 opening braces and commas in that text; transformed subject and bodies remain subject to the 1 MiB renderer limit. The inliner can normalize HTML and does not establish byte-for-byte parity with the external service. Batch validation errors are per item, while a scoped storage failure rolls back all valid captures in that batch; retries are not idempotent. See [template-reference verification](docs/sprints/template-reference-workflow.md) for the tested subset and remaining limits.

Single requests are limited to 10 MiB, batch requests to 50 MiB, each message to 50 submitted recipients, and the combined expanded capture data to 32 MiB. Each text or HTML body is limited to 5 MiB of decoded UTF-8, and each generated MIME message, including encoded attachments and framing, to 10 MiB. These local limits approximate the reference service's published size guidance; see [size-limit checks](docs/sprints/json-email-size-limits-verification.md). Scoped accepted messages in a batch commit together; in standalone mode a storage failure can leave earlier messages saved before HTTP 500. Legacy automatic tagging runs after standalone capture, so an automatic-tag failure can also return HTTP 500 after the email and its application tag were saved. Retrying an uncertain or partially stored request may create duplicates. For an accepted capture, the response `MessageID` is a UUID and the stored MIME uses `<UUID@devlab.invalid>`; search `message-id:<UUID>` to find it. Explicitly configured standalone legacy email callbacks can make outbound HTTP requests. The [reference map](docs/sprints/postmark-simulator-plan.md) records ideas and remaining compatibility work.

### Locally suppressed recipients

Under **Settings → Projects**, select an environment to manage its email streams and suppressed recipients. Each stream has a separate local list; viewers can read it, and developers and administrators can add or remove addresses. Additions and removals are idempotent, and each list holds at most 10,000 addresses. Addresses and creation times are stored in the local database and its backups; deleting the environment deletes its lists.

For this environment's `/email`, `/email/batch`, `/email/withTemplate` and `/email/batchWithTemplates` requests, DevLab checks the selected stream's list and rejects a whole message if any To, Cc or Bcc recipient is on it. A single request returns HTTP 422 with error code 406; a batch reports 406 for that item while preserving result order. Rejected messages create no capture or email-event callbacks.

The default stream's list also applies to multipart `POST /v3/{domain}/messages`, prebuilt MIME `POST /v3/{domain}/messages.mime` and personalized JSON `POST /v3/mail/send` requests. Unless bypassed, if any recipient in one of these requests is listed, the entire request returns HTTP 422 and nothing is captured or queued. Future scheduled submissions are checked at submission time; messages already in the queue are not rechecked. These mixed-recipient rules are local simulation choices; real services may behave differently. Validation-only requests check fields without consulting the list. Standalone mode is unaffected. Simulated bounce events do not change the list. This feature sends no real email.

For a personalized JSON request, `mail_settings.bypass_list_management.enable` may be explicitly set to `true` to bypass this list for that request. Narrower suppression-reason bypass options are unsupported when enabled. This setting does not apply to the other email APIs.

Scoped SMTP uses the same environment list. Unless explicitly bypassed, any suppressed effective recipient rejects the entire transaction after `DATA` with `550 5.7.1`; no capture or scheduled item is created. Scheduled and recipient-expanded submissions are checked when submitted, so later list changes do not affect work already queued. The header `X-SMTPAPI: {"filters":{"bypass_list_management":{"settings":{"enable":1}}}}` explicitly bypasses the full list for that transaction; an omitted setting or `0` uses the list. Standalone SMTP keeps its existing behavior. This is a local simulation and need not match a real service's suppression behavior.

The scoped management API uses `GET`, `POST` and `DELETE /api/v1/environments/{env}/email-suppressions`; mutations take JSON such as `{"email":"test@example.test"}`. Omit `stream` for the default or pass `?stream=alerts` to select a named list. The compatible client endpoints on the email API listener support `GET /message-streams/{stream}/suppressions/dump`, `POST /message-streams/{stream}/suppressions` and `POST /message-streams/{stream}/suppressions/delete`. These manipulate the same environment lists and never contact an external provider. Refer to the [workflow and verification status](docs/sprints/email-stream-workflow.md) for access rules and limits.

## Email API with personalized requests

MIM DevLab exposes a SendGrid v3 Mail Send stub on port 8100:

```
POST /v3/mail/send
Authorization: Bearer <MP_SENDGRID_API_KEY>
Content-Type: application/json
```

Point your application's SendGrid SDK at the stub by setting the API base URL to `http://localhost:8100`. The endpoint accepts selected SendGrid v3 JSON fields, including `personalizations`, `from`, `subject`, `reply_to` or `reply_to_list`, `content`, `attachments`, `custom_args`, `categories` and custom headers, and stores each message in the MIM DevLab mailbox. Custom headers can be supplied globally and per personalization; recipient-specific values override global values using case-insensitive header names. Header values must be strings, and invalid or reserved names are rejected before any recipient is captured. In a project workspace, an HTTP `X-MessagePit-Correlation-ID` takes precedence over correlation headers in the JSON body. In standalone mode, authentication is skipped when `MP_SENDGRID_API_KEY` is empty. Shared mode requires an environment-scoped developer credential.

The entire JSON request must contain valid UTF-8 and paired Unicode surrogate escapes, including fields this local adapter otherwise ignores. Invalid Unicode returns HTTP 400 before capture or scheduling, including for validation-only and gzip requests. Valid supplementary characters and literal backslash text are preserved. See [JSON Unicode checks](docs/sprints/json-email-unicode-verification.md).

Without an available local template, every request must include at least one content item with a nonempty type and value. Missing, null or empty content and attachment-only requests return HTTP 400 without storing or scheduling an email. See [content validation checks](docs/sprints/sendgrid-content-required-verification.md).

Clients may send the JSON body with `Content-Encoding: gzip`. Both the compressed request and its decoded JSON are independently limited to 10 MiB; the existing expanded-capture limits also apply. Invalid gzip streams and unsupported or multiple content encodings return HTTP 400, and an oversized body returns 413 before capture. Ordinary uncompressed requests remain supported. Compressed requests use the same authentication, scheduling and validation-only behavior as other requests.

To validate a request without capturing or scheduling email, set `"mail_settings":{"sandbox_mode":{"enable":true}}` or use the shared validation-only header above. An accepted validation-only request returns HTTP 200 with an empty body and creates no inbox message, scheduled capture or email callback. A boolean `false` or an omitted setting keeps ordinary capture behavior when the header is also omitted or false, returning HTTP 202 when accepted. Invalid sandbox settings return HTTP 400; enabled validation-only requests cannot include other `mail_settings`. Workspace authentication and the applicable request and MIME limits still apply, and the environment or credential is rechecked before success.

The JSON email endpoint rejects unsupported root `asm`, `ip_pool_name`, `sections` and `mail_settings.spam_check` fields and the `On-Behalf-Of` header instead of treating them as successful local captures. This also applies to validation-only requests and explicit null or disabled values. See [unsupported-option checks](docs/sprints/sendgrid-unsupported-features-verification.md#delivery-and-rendering-option-follow-up).

This validates DevLab's supported local subset, not every provider rule: some other request fields are ignored, and sender-domain authorization and external delivery are not checked. Unlike the external sandbox's template handling, DevLab resolves and renders the referenced local template in its own environment, so unavailable templates or invalid template data fail. See [validation-only checks](docs/sprints/email-validation-only-verification.md) for the tested scope.

An ordinary JSON email request can include `"mail_settings":{"footer":{"enable":true,"text":"...","html":"..."}}`. The supplied footer is appended to matching UTF-8 text and HTML parts after substitutions or template rendering; its own text is literal. For an HTML document, it is inserted before the first closing `body` tag; for a fragment, it is appended. Scheduled captures retain the resulting content. Each footer field is limited to 64 KiB, and the expanded batch is bounded; malformed settings and non-UTF-8 matching parts are rejected. An omitted or false `enable`, empty footer fields, or an absent matching content part produces no footer. There is no account-wide default footer. Validation-only requests still reject other mail settings, including a footer. See [local footer checks](docs/sprints/email-footer-verification.md) for the supported subset.

New SendGrid captures show and search representable `custom_args` in the shared **Application metadata** section. Personalization values override matching global keys. Unlike Postmark metadata, the arguments also remain in the existing `X-SMTPAPI` raw email header. Arguments containing control characters or empty names, those exceeding the shared 10 KiB JSON limit, and arguments whose extra copy would exceed the scoped batch limit remain capturable; the detail view reports that they are unavailable there and points to the raw header. They are not indexed as application metadata. Older captures keep their original headers but are not backfilled into this view. Do not put secrets in custom arguments unless their presence in raw email, the search index and backups is acceptable.

Top-level `categories` on new personalized email requests appear as ordinary DevLab email tags on every resulting capture and can use the same exact tag filter. The shared representation accepts up to 20 distinct, case-sensitive tags, each at most 1,000 Unicode characters and 4,000 UTF-8 bytes, with at most 16,000 bytes in total. Blank values and control characters are not representable. These are DevLab's limits; the actual provider has different category constraints. To preserve the existing local request contract, an unrepresentable category list or a tag copy that exceeds the scoped batch budget does not reject an otherwise valid email. Its detail view reports that some tags could not be added, and the decoded categories remain in the `X-SMTPAPI` header. Existing application metadata has priority within the batch budget. Earlier captures are not backfilled.

Each personalization may provide a `substitutions` object to replace literal tags in its subject, plain and HTML content, and reply-to email addresses and display names. The same replacements apply to all recipients in that personalization; different personalizations can have different values. Custom headers, metadata and attachments are not substituted. Keys must be nonempty and values must be strings. Duplicate keys, malformed Unicode, null values and more than 550 entries or 100,000 UTF-8 bytes of keys and values per personalization are rejected before capture. Replacements are literal and nonrecursive; the longest matching tag wins when tags overlap. Do not include secrets unless storing them in captured content and backups is acceptable.

For requests with substitutions, the combined rendered subject, body and reply-to fields across To-recipient captures are limited to 32 MiB in standalone and workspace modes; an oversized expansion returns HTTP 413 before capture. Workspace requests and scheduled requests in any mode also retain the 32 MiB limit for complete generated capture data. Attachments and other headers count toward the latter limit, not the substitution expansion limit. Unscheduled standalone recipients are stored separately, so a later storage failure may leave earlier captures; retrying an uncertain request can create duplicates.

A project environment has an **Email templates** workspace for creating, editing, previewing and deleting reusable subject, plain-text and HTML content, with an optional application reference for supported client formats. A viewer can read and preview; a developer or project administrator can make changes. Up to 100 templates belong to each environment, and edits use revisions to prevent silent overwrites. Preview renders locally without creating a capture or contacting a service. Template contents and rendered messages are stored in DevLab and its backups; use synthetic data where appropriate. Deleting an environment deletes its templates, but deleting a template does not delete existing captures.

To reuse an existing template or layout in the same environment, select it and choose **Duplicate as draft**. The current editor content, including unsaved changes or a loaded older version, is copied into a new unsaved draft. Enter a name and, for a layout, a new reference; application references are cleared to avoid collisions. A copied message uses the current version of its selected layout. Saving creates an independent template using the existing permissions and validation. See [template copy checks](docs/sprints/email-template-duplicate-workflow.md).

**Version history** retains the 20 most recent saved versions of each template, including its current version. A viewer may inspect and preview an older version; a writer can load it and save to create a new current version. A changed template or a reference used by another template must be resolved before saving. When upgrading, only the current version of each existing template can be preserved; earlier versions cannot be recovered. Deleting a template or its environment also deletes its history. Selected multipart and SMTP/MIME clients can specify a retained revision as described above; other client formats use the current version. See [version history checks](docs/sprints/email-template-history-workflow.md).

In open and local-account workspaces, a supported Mail Send request can specify the local template ID as `template_id` and an object as each personalization's `dynamic_template_data`. The ID comes from the template workspace and is valid only in its own environment; it is not an external provider template ID. Each personalization renders the saved subject and bodies using its own data before the shared inbox stores the result. Valid request-level subject and content are checked but the saved template determines the captured subject and bodies. The request-level `reply_to` and `reply_to_list` email and name fields can also contain supported template expressions; each personalization renders them with its own data as plain header text. Rendered addresses and display names are validated, and list addresses must be unique within each personalization, before any message is captured or queued. Invalid input returns HTTP 400; subject, body and reply-to expansion exceeding 32 MiB across To-recipient captures returns HTTP 413. Mixing the template with personalization `substitutions` is rejected. The sender and recipients are still required. Scoped batches commit together; after an uncertain response, inspect the inbox before retrying because requests are not idempotent. See [dynamic reply verification](docs/sprints/sendgrid-dynamic-reply-verification.md).

The local renderer supports Mustache-style variables such as `{{user.name}}`, sections and inverted sections. Use `{{#each items}}{{.}}{{else}}No items{{/each}}` to repeat content for a JSON array and optionally show a fallback when the array is empty, missing or null; nested and dotted array paths are supported. A present non-array fails the preview or capture. Use `{{#with user}}{{this.name}}{{else}}No user{{/with}}` to change context to a JSON object. A missing or null object selects the optional fallback; other non-object values are rejected. Within an explicit loop or object context, `{{this}}` refers to the current item and `{{this.name}}` accesses its properties without falling back to a parent. Unqualified names retain the existing parent fallback; `{{#each this.items}}` iterates a current-item array. Inside a loop, `{{@index}}` is its zero-based item position; nested loops use the innermost index, and an empty nested-loop fallback uses the enclosing index. Outside explicit loops and object contexts, `this` keeps its existing meaning as a model field. `else if`, parent-index paths and parent paths are not supported. HTML values are escaped by default; triple braces explicitly insert raw HTML. Subject and plain-text values are not HTML escaped. Missing and null values render empty. This is a bounded subset, not a full template language: other helpers, partials and custom delimiters are unavailable. A subject is limited to 4,096 bytes, each template body to 64 KiB, and each data object to 32 KiB, 1,000 nodes, 16 nesting levels, 100 items per array and 4,096 bytes per string. Section nesting, rendering work and output are also bounded; rendered subject and bodies total at most 1 MiB per personalization and the existing scoped 32 MiB batch limit still applies. Duplicate JSON keys, invalid Unicode, header injection and unsupported syntax fail before capture.

Templates are available in project workspaces backed by local SQLite; the legacy standalone mailbox, including rqlite, does not provide this workflow and rejects template IDs. Root-level `dynamic_template_data` and `substitutions`, personalization-level `template_id`, and other provider template APIs remain unsupported. This is a subset, not the complete SendGrid API: other unsupported fields can still be ignored. Do not treat a captured message as proof of external delivery or unlisted behavior.

Set `send_at` at the request or personalization level to an integer Unix timestamp to schedule a local capture; a personalization overrides the request value. Omitted or past times capture immediately, and future times may be at most 72 hours away. A request can mix immediate and future captures. Messages with the same future time share one entry in **Scheduled emails**; canceling that entry cancels the whole group. Immediate captures and all future groups commit together, including in standalone mode when a schedule is supplied. Invalid times or duplicate fields at the request or personalization level return HTTP 400, an oversized expanded request returns 413, and a full queue returns 429 without partial acceptance. The endpoint returns `202` without a queue ID; inspect the shared queue to manage accepted work. Queued templates are rendered at submission and are unaffected by later template edits. In standalone mode, failed post-capture actions are logged after commit and are not retried as a new capture. Explicit `send_each_at` is unsupported. An accepted capture is local simulation, not external delivery. See [JSON email scheduling verification](docs/sprints/json-email-scheduling.md) for limits and recovery behavior.

Applications can create a local batch ID with `POST /v3/mail/batch`, include it as `batch_id` in JSON email submissions or in an SMTP `X-SMTPAPI` header, and pause, cancel or resume the grouped scheduled captures using the compatible `/v3/user/scheduled_sends` endpoints or the existing **Scheduled emails** view. IDs are valid for new submissions for ten days. A pause or cancellation must be set at least ten minutes before the earliest pending capture; paused captures expire 72 hours after their due time, and canceled captures are discarded when due. Immediate captures are accepted only while the batch is active and cannot be undone. See the [batch scheduling workflow](docs/sprints/scheduled-email-batch-workflow.md) for access, limits and verification.

Attachments require a filename and non-empty base64 content. Optional `type`, `disposition` and `content_id` are preserved; omitted type defaults to `application/octet-stream` and omitted disposition to `attachment`. The `contentId` spelling emitted for plain attachment objects by the tested SendGrid Node SDK is also accepted. Conflicting spellings and malformed attachments are rejected before capture. Attachments and message content share the MIME part limit below.

A personalization may override the message-level subject or sender. If the message has no global subject, every personalization needs its own. Empty, null or invalid subject and sender overrides are rejected before capture. The global sender is still required. DevLab does not check that sender domains match or are authenticated by SendGrid; a successful local capture does not prove a provider would send it. Other personalization overrides remain incomplete.

Use either `reply_to` for one reply address or `reply_to_list` for up to 1,000. They cannot be combined. Addresses in the list must be unique, comparing local parts exactly and ASCII domain letters case-insensitively; malformed addresses, invalid display names and explicit nulls are rejected before capture. An empty list produces no Reply-To header. These fields describe the captured email; DevLab does not send replies.

Custom header names must be valid and unique, ignoring case; reserved SendGrid and generated MIME headers cannot be overridden. Content types must be valid MIME media types, To, Cc, and Bcc addresses must be valid, and Bcc display names cannot contain newlines or disallowed control characters. These fields are validated before messages are stored.

As a local extension, text content may specify a MIME charset parameter. DevLab encodes non-UTF-8 text in that charset and checks that its inbox can recover the original Unicode; unsupported or unrepresentable text returns HTTP 400 before capture. A request may prepare at most 4,096 non-UTF-8 text parts across personalizations, and encoded text is limited to 32 MiB across recipients; exceeding either limit returns HTTP 413 before capture. UTF-8 content keeps its existing behavior. This extension does not establish that an external provider accepts charset parameters. See [text charset checks](docs/sprints/sendgrid-text-charset-verification.md).

JSON email requests can include `tracking_settings.open_tracking.enable`, `tracking_settings.click_tracking.enable` and `tracking_settings.click_tracking.enable_text` as booleans. The shared email detail shows each explicitly requested value without adding pixels or rewriting links; omitted values remain unspecified. Unsupported tracking options and malformed or duplicate fields return HTTP 400. See [JSON tracking checks](docs/sprints/json-email-tracking-verification.md).

The stub accepts at most 1,000 personalizations and 1,000 total To, Cc, and Bcc recipients, matching the documented [SendGrid request limits](https://www.twilio.com/docs/sendgrid/api-reference/mail-send/errors). Within one personalization, an address may appear only once across To, Cc and Bcc; DevLab compares parsed local parts exactly and ASCII domain letters case-insensitively, and returns HTTP 400 before capture on duplicates. Separate personalizations remain separate local work. It creates one captured email per To address. Each capture retains its personalization's Bcc recipients as metadata for authorized inbox inspection and `bcc:` or free-text search; the generated raw MIME omits them. Cc and Bcc do not create separate captures; approved scoped callbacks can simulate events for those recipients. Previously discarded SendGrid Bcc recipients cannot be recovered from older messages. In standalone mode, the configured legacy `MP_WEBHOOK_URL` receives the capture summary, including its Bcc metadata; project captures do not invoke that global webhook. See [recipient checks](docs/sprints/sendgrid-recipient-uniqueness-verification.md).

An explicit `mail_settings.bcc` request adds its enabled email address to the first personalization's blind-copy metadata and counts toward the same recipient limit. The address is omitted from raw MIME and does not produce a separate inbox capture. Disabled or omitted settings add nothing; an enabled setting requires a valid, nonduplicate address. Validation-only requests validate the setting without storing email. See [blind-copy setting checks](docs/sprints/json-email-blind-copy-verification.md).

In project workspace mode and for scheduled requests in any mode, one request's expanded raw email bytes plus twice the JSON-serialized Bcc metadata are limited to 32 MiB. In all modes, expanded Bcc metadata alone is subject to the same weighted limit. Oversized requests return HTTP 413 before capture. These are per-request budgets, not limits on total concurrent memory; the original JSON request remains limited to 10 MiB. Back up the database before downgrading: older versions can discard metadata-only Bcc recipients when reindexing.

The SendGrid server defaults to `127.0.0.1:8100` (loopback only). Set `MP_SENDGRID_BIND_ADDR=0.0.0.0:8100` to expose it on all interfaces (e.g. inside Docker). Pass `--sendgrid ""` to disable it entirely (an empty `MP_SENDGRID_BIND_ADDR` is ignored).

### Email event webhooks

In standalone mode, when `MP_EMAIL_WEBHOOK_URL` is set, MIM DevLab simulates selected email event sequences for captured messages — one `POST` per event, in order:

```
processed → delivered
```

The simulation applies to standalone captures through both the email API and SMTP. Project-scoped captures do not invoke this global callback. No `custom_args` are required, and a simulated event does not establish real delivery.

#### Project-scoped email events

To send simulated events from a project workspace to an application under test, a workspace administrator can approve exact receiver URLs and their IP ranges under **Settings → Integration → Simulated email events → Email event receivers**. Approved receivers automatically receive events for supported new captures and scheduled captures when released. Saving does not contact a receiver; changes apply without another restart. Open workspaces do not require sign-in. Alternatively, a server operator can create a separate policy file and set `MP_SCOPED_EMAIL_CALLBACK_POLICY_FILE` or `--scoped-email-callback-policy-file` to its path. The operator file takes precedence over saved settings and makes that receiver list read-only:

```json
{
  "targets": [
    {
      "environment_id": "your-test-environment-id",
      "url": "http://127.0.0.1:9000/email-events",
      "allowed_ips": ["127.0.0.1/32"]
    }
  ]
}
```

Each target applies only to its listed environment. This policy is independent of incoming email, SMS and webhook replay policies; approving one does not approve the others. A file can contain up to 100 targets, with up to 32 allowed CIDR ranges per target. The destination is resolved from the DevLab process or container, so loopback refers to that network namespace. HTTP and HTTPS are supported; HTTPS uses the configured system trust roots. URLs with credentials or fragments are rejected. DevLab does not use a proxy or follow redirects for these requests, and it rechecks the policy, environment and message ownership before each attempt and around DNS resolution. Protect the policy file from untrusted writes and update it atomically. A missing or invalid configured policy fails startup; if it becomes unavailable later, new scoped captures fail temporarily rather than silently dropping requested events.

Email captured through supported SMTP and email API paths, including scheduled captures when released, produces one event sequence for each intended recipient and approved destination. SMTP and prebuilt MIME captures use their envelope recipients; personalized API batches keep their recipient and copy assignments separate. The event body identifies its own recipient and contains no automatic copy of the email body or other recipients. Application-supplied event arguments and URLs can contain sensitive data and are included as configured. Each request has `X-MIM-DevLab-Simulation: true`; the resulting statuses are test scenarios, not evidence of real delivery.

Scheduled captures accepted before this feature may not retain enough information to reconstruct their original recipients. Those legacy captures still enter the inbox when due, but do not generate email events when their recipient selection is unknown. Newly scheduled captures preserve the available selection even if the event policy is enabled later.

The workspace database holds up to 4,096 pending sequences across environments, shared with incoming-email simulations; a sequence's encoded event data is limited to 64 KiB. The capture, activity record and pending work commit together. If the queue is full, an immediate capture fails with a temporary response and no partial batch; scheduled captures remain queued for retry. Up to 16 workers run per process, with a shared rate of 20 attempts per second and burst of 20. Each event has up to two recorded attempts during uninterrupted execution, a three-second network timeout and a 150 ms retry delay for network errors, HTTP 429 and 5xx. A failed event stops its sequence. DevLab stores event IDs with pending work so receivers can detect retries. A crash or storage failure after an uncertain response may cause the same event to be delivered again; repeated interruptions can produce additional attempts. After an unclean stop, recovery may wait for the 30-second lease to expire. Event delays are capped at 10 seconds in project workspaces.

Scoped events are unsigned unless a stable `MP_EMAIL_WEBHOOK_SIGNING_KEY` is configured. When set, the key signs the timestamp and exact JSON bytes using the headers described below. In workspace mode, a configured signing key is validated at startup even if no receiver has yet been approved; it must be a valid P-256 key. The private key is not added to the callback queue. Pending signed sequences stop if the configured key changes; pending unsigned sequences remain unsigned. Protect the database and backups: queued destinations, recipients, event fields and application arguments may be sensitive. Deleting a captured message or its environment removes its pending work and activity. An administrator's policy authorizes these callbacks for captured messages; revoking the original capture credential does not cancel an already accepted email or its scheduled capture.

In the existing email detail, **Callback activity** shows counts and up to ten recent attempt outcomes without destination URLs or recipient addresses. Authorized readers can also request `GET /api/v1/environments/{environment}/messages/{record}/callback`, which is returned with `Cache-Control: no-store`. Older messages without recorded activity are not replayed automatically. Single-instance local testing does not establish multi-instance operation or complete provider compatibility.

To test a different outcome for an existing capture without changing the sending application, a project developer can open **Simulate email events** in its detail, choose a recipient and scenario, and provide an email-event receiver approved for that environment. The recipient is the value entered for the test; DevLab does not verify that it was an original envelope recipient. The default event-array format sends the captured Message-ID when available and supported `X-SMTPAPI` categories and event arguments or `X-Notification-Id`. The single-object format supports delivery, bounce, open, click, complaint, unsubscribe and resubscribe simulations. Bounces and complaints include the sender and subject; engagement details are synthetic. The body and attachments are not automatically included, but event metadata may contain sensitive information. These outcomes do not prove actual delivery or engagement and do not change the local suppression list.

The same operation is `POST /api/v1/environments/{environment}/messages/{record}/simulate-events` with JSON such as `{"recipient":"user@example.test","callback_url":"http://127.0.0.1:9000/email-events","scenario":"bounce"}`. Scenarios are `delivered`, `deferred`, `bounce`, `blocked`, `dropped`, `open`, `click`, `spamreport`, `unsubscribe`, `group_unsubscribe` and `group_resubscribe`. Set `event_format` to `object` for `delivered`, `bounce`, `open`, `click`, `spamreport`, `unsubscribe` or `group_resubscribe`; omit it or set it to `array` for the existing lifecycle. For a click in either format, the optional `link_url` selects an absolute HTTP or HTTPS test link. The link is sent to the receiver, but DevLab never fetches it; omitted or empty uses a synthetic example URL. Object events are unsigned, even when a signing key is configured for array events. The request is limited to 32 KiB, each URL to 2,048 bytes, the source email to 35 MiB, parsed headers to 1 MiB, and encoded event sequences to 64 KiB. HTTP 202 means queued, not delivered. The shared queue enforces destination approval, retries and ownership checks described above. Permission is checked when work is committed; revoking the initiating credential later does not cancel accepted event work. Withdrawing receiver approval or deleting the capture stops future attempts; an in-flight request cannot be recalled.

For single-object events, captures with more than one tag, unavailable metadata or ambiguous required headers return HTTP 422 rather than silently dropping information. Bounce and complaint IDs and inactive/reactivation fields are synthetic; there is no associated bounce lookup or suppression change. Resubscription events set the message ID and tag to null and use empty metadata. The generated trace ID stays the same across retries. For other events, the client-facing Message-ID is restored for captures from the compatible JSON email adapter; other sources keep their original Message-ID, or receive a synthetic event ID if none exists. This format requires SQLite, uses the existing retry schedule rather than the reference provider's schedule, and does not support HTTP Basic credentials in receiver URLs.

#### Simulated incoming email

To test an application's incoming-email handler, a workspace administrator can approve an exact URL and its IP ranges under **Settings → Integration → Incoming email receivers**. The approval applies immediately to this environment and is separate from SMS and webhook replay approvals. Saving does not contact the receiver. In an open workspace, settings are available without sign-in. Alternatively, a server operator can set `MP_SCOPED_INBOUND_EMAIL_POLICY_FILE` or `--scoped-inbound-email-policy-file` to a separate policy file:

```json
{
  "targets": [
    {
      "environment_id": "your-test-environment-id",
      "url": "http://127.0.0.1:9000/incoming",
      "allowed_ips": ["127.0.0.1/32"]
    }
  ]
}
```

An operator file takes precedence over saved settings and makes that receiver list read-only. Managed receiver URLs and IP ranges are stored in the workspace database, which may contain sensitive query values; protect it and its backups. Managed settings are removed with their environment. This policy is independent of the email-event, SMS-status and incoming-SMS policies because an incoming-email receiver obtains the captured email's contents. The exact-URL, CIDR, DNS, redirect and TLS rules above apply. A configured missing or invalid policy fails startup; an unavailable policy or full queue returns HTTP 503, and an unapproved receiver returns HTTP 403. The receiver URL resolves inside the DevLab process or container.

Open a captured email and choose **Simulate incoming email**, or send `POST /api/v1/environments/{environment}/messages/{record}/incoming` with an authorized developer session or service credential:

```json
{
  "recipient": "test+case42@example.test",
  "callback_url": "http://127.0.0.1:9000/incoming"
}
```

HTTP 202 returns a generated event `id` after pending work and activity commit together. It means queued, not accepted by the receiver; check **Callback activity** for the outcome. The request is explicit and does not send a real email. A retry after an uncertain API response can queue another simulation.

The receiver gets one JSON object with a stable `MessageID`, `MessageStream` of `inbound`, `OriginalRecipient`, plus-address `MailboxHash`, parsed `From`/`To`/`Cc`/`Bcc` fields, `Subject`, `ReplyTo`, `Date`, `TextBody`, `HtmlBody`, `Headers` and `Attachments`. Attachment objects contain `Name`, base64 `Content`, `ContentType`, `ContentLength` and `ContentID`, including named inline parts. Attachment content retains the decoded bytes, and its normalized content type retains MIME parameters such as charset. Address lists and headers come from the retained MIME message; envelope-only blind recipients are not invented as MIME headers. Headers are MIME-parser-decoded, ordered alphabetically by name and retain repeated values. The date header is preserved or empty. `Tag` remains empty; spam analysis, automatic routing and complete provider compatibility are not simulated. The selected format follows the [incoming webhook reference](https://postmarkapp.com/developer/webhooks/inbound-webhook), but the workspace uses one provider-neutral action.

For a message with a nonempty `In-Reply-To` or `References` header and an authored plain-text body, `StrippedTextReply` contains a best-effort local extraction of the reply. It is empty for HTML-only or non-reply messages and when the plain-text body exceeds 256 KiB or 10,000 line breaks. The parser recognizes common quoted-reply and signature conventions; it can miss or remove text in other formats, so use the unchanged `TextBody` when accuracy matters. Messages already queued before this feature retain their original empty field and stable retry payload. Drain pending incoming-email work before rolling back to a version that predates payload versioning.

The entire selected email is disclosed to the approved receiver, including any sensitive information in its headers, body and attachments. Incoming-email requests are unsigned and do not add receiver authentication headers; HTTP does not encrypt them. Captured MIME is limited to 35 MiB and its generated JSON to 48 MiB, with at most two incoming payloads prepared or in flight per process. The queue stores the recipient, destination, event ID, authority and payload digest, not a second copy of the message. It rebuilds the payload from the captured email for each attempt and stops if the content changes. Preparing an attempt has a 30-second limit in addition to the network timeout.

The shared queue's bounded retries, lease and at-least-once behavior above apply. Policy, environment and capture ownership are rechecked before each attempt and around connection setup. A service credential used to request the simulation is rechecked; a human's permission is checked when work commits, and later sign-out does not cancel accepted work. Pending simulations stop if the workspace changes between open and local-account modes. Deleting the capture or withdrawing approval stops future attempts but cannot recall a request already in flight. The event ID can be used by a receiver to detect replay. [Local workflow evidence](docs/sprints/simulated-inbound-email-workflow.md) records tested cases and limits.

Each request body is a JSON array holding a single event (SendGrid batches events that land in the same window; MIM DevLab sends them individually so the ordering stays visible in development):

```json
[
  {
    "email": "recipient@example.com",
    "timestamp": 1714000000,
    "smtp-id": "<abc123@messagepit>",
    "event": "delivered",
    "response": "250 2.0.0 OK",
    "category": ["welcome"],
    "sg_event_id": "rbtnWrG1DVDGGGFHFdun0A",
    "sg_message_id": "142d9f3f351f2dad77c8.messagepit",
    "notification_id": "<value from custom_args>"
  }
]
```

Every key in `custom_args` is flattened onto each event as a top-level field, exactly as real SendGrid does — so `notification_id` keeps working unchanged. `categories` from the v3 payload arrive as `category`.

Event-specific fields match the real API: `response` on `delivered`/`deferred`, `reason` + `status` + `type` + `bounce_classification` on `bounce`, `reason` + `status` on `dropped`, `useragent` + `ip` on `open`/`click`, and `url` + `url_offset` on `click`.

#### Delivery scenarios

The default lifecycle is `processed → delivered`. To exercise the failure and engagement branches, select a scenario either with a `mp_scenario` custom arg or by addressing the recipient with a matching local part or plus-tag (`bounce@example.com`, `user+bounce@example.com`). An explicit `mp_scenario` wins over the address.

| Scenario | Event sequence |
|---|---|
| `delivered` (default) | `processed` → `delivered` |
| `open` | `processed` → `delivered` → `open` |
| `click` | `processed` → `delivered` → `open` → `click` |
| `deferred` | `processed` → `deferred` → `delivered` |
| `bounce` | `processed` → `bounce` (`type: bounce`, 5.1.1) |
| `blocked` | `processed` → `bounce` (`type: blocked`, 5.7.1) |
| `dropped` | `processed` → `dropped` |
| `spamreport` | `processed` → `delivered` → `spamreport` |
| `unsubscribe` | `processed` → `delivered` → `unsubscribe` |
| `group_unsubscribe` | `processed` → `delivered` → `group_unsubscribe` |
| `group_resubscribe` | `processed` → `delivered` → `group_resubscribe` |

```json
{
  "personalizations": [{ "to": [{ "email": "user@example.com" }] }],
  "custom_args": { "notification_id": "42", "mp_scenario": "bounce" }
}
```

Set `--email-webhook-event-delay` (`MP_EMAIL_WEBHOOK_EVENT_DELAY`, e.g. `2s`) to space the events out. The default is `0`.

Webhooks are signed using ECDSA P-256 / SHA-256, with the signature and timestamp in the same headers real SendGrid uses:

| Header | Description |
|--------|-------------|
| `X-Twilio-Email-Event-Webhook-Signature` | Base64-encoded ECDSA signature |
| `X-Twilio-Email-Event-Webhook-Timestamp` | Unix timestamp as a string |

The payload that is signed is `timestamp + body` (timestamp string concatenated with the raw JSON body).

#### Key pair setup

Provide a stable key pair so the public key doesn't change across restarts:

```bash
# Generate the private key once (SEC1 DER, base64) — set as MP_EMAIL_WEBHOOK_SIGNING_KEY
export MP_EMAIL_WEBHOOK_SIGNING_KEY="$(openssl ecparam -name prime256v1 -genkey -noout \
  | openssl ec -outform DER 2>/dev/null \
  | base64 | tr -d '\n')"

# Derive the matching public key from THAT private key (PKIX DER, base64)
# — set as SENDGRID_WEBHOOK_PUBLIC_KEY in your app
printf '%s' "$MP_EMAIL_WEBHOOK_SIGNING_KEY" | base64 -d \
  | openssl ec -inform DER -pubout -outform DER 2>/dev/null \
  | base64 | tr -d '\n'
```

The public key must be derived from the same private key — running the generate step twice gives two unrelated keys and every signature check fails.

```bash
# (optional) sanity-check the private key
printf '%s' "$MP_EMAIL_WEBHOOK_SIGNING_KEY" | base64 -d | openssl ec -inform DER -noout -check
```

If `MP_EMAIL_WEBHOOK_SIGNING_KEY` is empty and `MP_EMAIL_WEBHOOK_URL` is set, MIM DevLab auto-generates a key pair at startup and logs the public key — useful for one-off testing but not stable across restarts.

#### SMTP vs. SendGrid v3

In standalone mode, both capture paths use the simulated event callback. Messages sent over SMTP have no `custom_args` in events unless supplied in `X-SMTPAPI` as `unique_args`. A single string `category` remains a string in the event, while an array remains an array; the email API uses an array. The event decoder and tag indexing apply different limits to otherwise valid headers. Scenario selection by recipient address works over SMTP too, or set `X-MessagePit-Scenario` directly.

## Building

Requires Go 1.25+ and Node 22+.

```bash
make run     # build UI + binary and run with dev defaults
make install # build UI + binary and install to $GOPATH/bin
make test    # run Go test suite
make ui      # build frontend assets only
make build   # compile the binary only (requires ui assets)
```

The server, storage and POP3 test helpers use temporary databases by default and do not use the application's `MP_DATABASE` setting. To exercise those helpers against a specific test database, set `MP_TEST_DATABASE` explicitly. **These tests delete captured messages in that database:** use only a disposable, isolated database containing synthetic data, and run packages serially with `go test -p 1` when sharing it. The [rqlite storage verifier](scripts/verify-rqlite-storage.py) creates its own isolated node.

The [populated-workspace verifier](scripts/verify-populated-workspace.py) creates its own disposable local-account instance and seeds synthetic users, groups, projects, environments, captures and API mocks. It checks access, search, pagination and account lifecycle, then removes its container and database. Supply `--browser-cli` to include the interface checks; otherwise they are explicitly skipped. See the [verification record](docs/sprints/populated-workspace-verification.md) for prerequisites, scale and limits.

## Configuration

All flags can also be set via environment variables (e.g. `--smtp` → `MP_SMTP_BIND_ADDR`, `--twilio` → `MP_TWILIO_BIND_ADDR`).

| Flag | Env var | Default | Description |
|------|---------|---------|-------------|
| `--smtp` | `MP_SMTP_BIND_ADDR` | `0.0.0.0:1025` | SMTP bind address |
| `--sendgrid` | `MP_SENDGRID_BIND_ADDR` | `127.0.0.1:8100` | Email API capture bind address (`--sendgrid ""` to disable) |
| `--sendgrid-api-key` | `MP_SENDGRID_API_KEY` | | Standalone SendGrid Bearer token, Mailgun Basic password and Postmark server token (authentication skipped when empty) |
| `--twilio` | `MP_TWILIO_BIND_ADDR` | `[::]:8200` | Twilio SMS ingest bind address |
| `--oursms` | `MP_OURSMS_BIND_ADDR` | `127.0.0.1:8201` | Scoped observed-client SMS adapters' bind address; empty flag disables them |
| `--twilio-auth-token` | `MP_TWILIO_AUTH_TOKEN` | | Standalone SMS API credential and optional simulator signing key |
| `--twilio-webhook-url` | `MP_TWILIO_WEBHOOK_URL` | | URL to POST SMS status callbacks to (fallback when no per-request `StatusCallback`) |
| `--scoped-callback-policy-file` | `MP_SCOPED_CALLBACK_POLICY_FILE` | | Administrator-approved environment destinations for scoped Twilio callbacks |
| `--scoped-inbound-sms-policy-file` | `MP_SCOPED_INBOUND_SMS_POLICY_FILE` | | Administrator-approved destinations for simulated incoming SMS bodies |
| `--twilio-callback-delay` | `MP_TWILIO_CALLBACK_DELAY` | `0s` | Callback delay and interval used for fetched simulated statuses |
| `--webhook` | `MP_WEBHOOK_BIND_ADDR` | `[::]:8300` | HTTP webhook capture bind address (`--webhook ""` to disable) |
| `--scoped-webhook-replay-policy-file` | `MP_SCOPED_WEBHOOK_REPLAY_POLICY_FILE` | | Administrator-approved destinations for project webhook replay |
| `--listen` | `MP_UI_BIND_ADDR` | `0.0.0.0:8025` | HTTP UI/API bind address |
| `--enable-prometheus` | `MP_ENABLE_PROMETHEUS` | disabled | `true` serves metrics through the UI; an address starts a separate listener |
| `--database` | `MP_DATABASE` | *(temporary file)* | SQLite database file path, or rqlite URL in standalone mode |
| `--email-webhook-url` | `MP_EMAIL_WEBHOOK_URL` | | URL to POST email delivery event webhooks to |
| `--email-webhook-signing-key` | `MP_EMAIL_WEBHOOK_SIGNING_KEY` | | Base64-encoded SEC1 DER ECDSA P-256 key; scoped events are unsigned when empty |
| `--scoped-email-callback-policy-file` | `MP_SCOPED_EMAIL_CALLBACK_POLICY_FILE` | | Administrator-approved destinations for scoped simulated email events |
| `--scoped-inbound-email-policy-file` | `MP_SCOPED_INBOUND_EMAIL_POLICY_FILE` | | Administrator-approved destinations for simulated incoming email contents |
| `--email-webhook-event-delay` | `MP_EMAIL_WEBHOOK_EVENT_DELAY` | `0s` | Delay between events in the email delivery lifecycle |

Run `messagepit --help` for the full list.

### Transport choices

The web UI and capture APIs use HTTP by default. To serve the UI over HTTPS, set `MP_UI_TLS_CERT` and `MP_UI_TLS_KEY`. To serve the email API, Twilio, OurSMS and webhook capture listeners over HTTPS, set `MP_CAPTURE_TLS_CERT` and `MP_CAPTURE_TLS_KEY`; the same pair is used for all enabled capture listeners, independently of the UI. Each pair can use PEM files or matching `sans:hostname` values for a temporary self-signed certificate.

SMTP accepts unencrypted connections by default. Set `MP_SMTP_TLS_CERT` and `MP_SMTP_TLS_KEY` to offer STARTTLS; add `MP_SMTP_REQUIRE_STARTTLS=true` to require it, or set `MP_SMTP_REQUIRE_TLS=true` for implicit TLS (often called SSL/TLS). These two required modes cannot be enabled together. For local-account mode without SMTP encryption, also set `MP_SMTP_AUTH_ALLOW_INSECURE=true`; the existing standalone mode does not require SMTP authentication by default.

In standalone mode, setting `MP_SMTP_AUTH` or `MP_SMTP_AUTH_FILE` requires a valid SMTP login; `MP_SMTP_AUTH_ACCEPT_ANY=true` accepts any login but leaves unauthenticated capture available. PLAIN and LOGIN are offered only after TLS unless `MP_SMTP_AUTH_ALLOW_INSECURE=true` is explicitly set. With no certificate, a configured standalone authentication option requires that opt-in. A password file does not by itself change optional STARTTLS into required STARTTLS. See [standalone SMTP authentication checks](docs/sprints/smtp-standalone-auth-transport-verification.md).

SMTP advertises `PIPELINING` after EHLO so compatible clients can send a group of envelope commands without waiting for each reply. Replies remain ordered, and each accepted recipient counts toward the configured limit, including recipients accepted for silent discard. See [SMTP pipelining checks](docs/sprints/smtp-pipelining-verification.md).

SMTP `SIZE` declarations accept one to twenty decimal digits and are checked against a configured maximum without integer overflow. A malformed or repeated declaration is rejected; the actual DATA size remains independently enforced. See [SMTP size checks](docs/sprints/smtp-size-declaration-verification.md).

SMTP advertises `SMTPUTF8` and `8BITMIME`. The optional `SMTPUTF8` MAIL parameter is valueless; repeated declarations or declarations with a value are rejected. Selected Arabic envelope, header and body captures are covered by [SMTPUTF8 checks](docs/sprints/smtputf8-parameter-verification.md).

SMTP envelope addresses can contain spaces and angle brackets inside a quoted local part, such as `"User <Name>"@example.test`. Spaces outside the quoted local part remain invalid. See [quoted SMTP address checks](docs/sprints/email-recipient-identity-verification.md#quoted-spaces-in-smtp-envelopes) for the tested subset.

SMTP capture compares parsed mailbox local parts exactly and ASCII domain letters without regard to case. For example, `User@example.test` and `user@example.test` are distinct recipients; changing only the domain's letter case identifies the same mailbox. This rule also applies to personalized and scheduled SMTP captures and their blind-copy checks.

Browsers require HTTPS or a supported loopback origin for PWA installation and Web Push, even when ordinary HTTP access is enabled.

### Open workspace without sign-in

Set `MP_OPEN_WORKSPACE=true` (or `--open-workspace`) to use projects, capture APIs and configured AI providers without local accounts or service credentials. Everyone who can reach this instance has administrator access to its workspace. Local-account mode and open-workspace mode are separate choices.

In open mode, captures go to the default environment unless a different one is selected. HTTP capture requests may set `X-DevLab-Environment` to an existing environment ID. Set `MP_OPEN_CAPTURE_ENVIRONMENT` (or `--open-capture-environment`) to an existing ID to choose the default for SMTP and HTTP clients that do not send that header; restart after changing it. **Settings → Integration** shows the selected environment's ID and connection instructions. An unknown configured default stops startup; an unknown requested HTTP environment is rejected.

With local shared accounts enabled, integrated metrics at the configured webroot's `metrics` path require a system-administrator session. A separate Prometheus listener is limited to a loopback address such as `127.0.0.1:9090` or `[::1]:9090`; a hostname that resolves to loopback is pinned to that address at startup. Startup fails for a non-loopback shared listener. Separate metrics have no application authentication and can contain instance-wide counts and tag names, so restrict access to the local host and use an authenticated TLS proxy if remote collection is needed. Standalone mode retains its configurable listener behavior.

Metrics are refreshed every 15 seconds and aggregate activity across environments. SMTP counters cover the SMTP listener, while `messagepit_messages_deleted_total` counts deleted email messages, including scoped deletions and retention; SMS and webhook deletions are not included. Selected, delete-all and search deletion each have focused two-request SQLite concurrency coverage. Mixed operations and other storage backends need further verification. These counters are process-local and reset on restart.

HTML stylesheet checks, link checks, and the screenshot asset proxy block loopback, private, link-local, multicast and selected non-global special-purpose addresses by default. The static policy uses the IANA registries last updated on 9 October 2025, retains specific globally reachable exceptions, and checks the embedded IPv4 address in IPv4-mapped, well-known NAT64 and 6to4 addresses. It conservatively blocks Teredo's `2001::/32` range. `--allow-internal-http-requests` (or `MP_ALLOW_INTERNAL_HTTP_REQUESTS`) allows internal requests when local resources are needed. This setting applies to all three features, so enable it only when captured message content is trusted. The policy is not exhaustive: registries change and public-looking addresses may route internally. Use outbound network controls appropriate to your deployment. See [inspection evidence](docs/sprints/inspection-network-verification.md) for the tested ranges and limits.

### Local sign-in for shared projects

Local username and password accounts let teams use shared projects without an SSO service. On the first start, choose an administrator password of 12–72 UTF-8 bytes. For example, on a local development machine:

```sh
export MP_LOCAL_AUTH=1 MP_UI_BIND_ADDR=127.0.0.1:8025
export MP_DATABASE="$PWD/messagepit.db"
read -r -s -p 'Initial administrator password: ' MP_LOCAL_ADMIN_PASSWORD; echo
export MP_LOCAL_ADMIN_PASSWORD
messagepit
unset MP_LOCAL_ADMIN_PASSWORD
```

Open `http://127.0.0.1:8025` and sign in as `admin`. The administrator can create local users in **Settings → Accounts**, add them under **Groups and members**, and grant each project separately under **Projects and environments**. There is no public self-registration. Usernames start with a lowercase letter or digit and contain 3–64 lowercase letters, digits, dots, underscores, or hyphens. Users can change their own password; administrators can reset a user's password or disable an account. Password changes invalidate existing sessions, and disabling an account removes its group and project grants. Usernames of disabled accounts cannot be reused.

The sign-in and signed-out pages can switch between English and Arabic, including the invalid-credentials message. The choice is shared with the workspace in the same browser. Switching languages requires JavaScript and browser storage to persist; with JavaScript disabled, the English sign-in form continues to work. Some server-generated errors and advanced pages remain English-only.

`MP_LOCAL_ADMIN_USERNAME` changes the initial administrator username. The bootstrap password is used only when the local account table is empty; changing it later does not replace an existing password. The application stores bcrypt password hashes rather than passwords. Sign-in attempts are rate-limited, and browser sessions expire after eight hours or on sign-out or restart. Service credentials belong to an environment rather than the person who issued them, so revoke any credentials that should stop working when an account is disabled.

The default local public origin is `http://127.0.0.1:8025`. Set `MP_LOCAL_PUBLIC_URL` to the exact public origin when using a different host or port. Remote local-account access uses HTTPS by default. To use HTTP on a development network, set `MP_ALLOW_INSECURE_HTTP=true` (or `--allow-insecure-http`) and an HTTP public origin; passwords, session cookies and service credentials then travel unencrypted. The same option permits remote HTTP credentials on the capture APIs. Forwarded headers do not establish transport security. When TLS terminates at a proxy, bind MIM DevLab to loopback and have the proxy connect over loopback. The sign-in limiter uses the direct peer address, so users behind one proxy share a limit. Local authentication cannot be combined with the existing UI, Send API, SMTP, or POP3 password-file options. The standalone mode remains available without sign-in.

The [HTTPS and sign-in operations guide](docs/sprints/session-proxy-operations.md) covers certificate configuration and rotation, the shared-proxy limit, recovery and its effect on users.

For offline administrator recovery, stop MIM DevLab, set `MP_LOCAL_ADMIN_PASSWORD` to a new password, and run `messagepit reset-local-admin /path/to/messagepit.db`. If the initial administrator had a custom username, add `--username <name>`; if the database uses a tenant prefix, add `--tenant-id <id>`. The command updates the existing account and invalidates its old sessions without initializing another tenant or applying schema migrations. It does not stop the server for you. Unset the password environment variable afterward.

### Shared access

Shared local-account mode requires a local SQLite database. The existing rqlite driver does not provide transactional commits or rollbacks, so it is rejected in shared mode to protect project isolation. Standalone rqlite remains available: email capture, selected-email deletion, delete-all and search deletion use atomic rqlite batches. One search deletion is limited to 1,000 matches; larger searches return an error without deleting messages, so narrow the search and retry. Some migration paths have not been converted to atomic batches. See [rqlite search deletion checks](docs/sprints/rqlite-search-delete-verification.md). Use HTTPS and appropriate access controls for a remote rqlite service. New shared database files are created with owner-only permissions; restrict access to existing database files and backups as well.

Old `MP_OIDC_*` settings are rejected at startup. Existing external identities do not become local accounts: create local users and explicitly grant their group and project access.

Only system administrators can access the existing instance-wide mailbox. Existing captures are associated with a reserved default environment; grant access to that project explicitly if a user needs it. System administrators can see all captures through the existing mailbox. Other users can inspect only the projects explicitly shared with them through the Projects page and environment APIs.

When shared authentication is enabled, capture listeners require an environment-scoped developer credential. SendGrid, observed-client SMS and webhook capture accept it as a bearer token; Mailgun uses it as the Basic Auth password with username `api`; Postmark uses the `X-Postmark-Server-Token` header; Twilio uses it as the Basic Auth password with the account SID as the username. SMTP accepts `mpt_<token-id>` as the username and the entire token as the password. Clients that require the same username and password may instead use the entire token for both. Credentials can be issued and revoked by a system or project administrator. Viewer tokens can read but cannot capture or manage credentials. Tokens expire after at most 24 hours, and their secret is displayed only once.

Each authenticated capture rechecks the credential's environment, role, expiry and revocation inside its SQLite write transaction. A revocation that commits first prevents the capture; if a capture already holds the write transaction, it can commit before revocation completes. Already committed captures remain. OurSMS batches and scoped SendGrid captures commit together. Standalone SendGrid stores recipients separately: on a storage failure it returns HTTP 500 and stops, but earlier captures remain. Retrying after an ambiguous or partial response can create duplicate captures; the stub does not provide request idempotency.

SMTP authentication requires TLS unless `--smtp-auth-allow-insecure` is explicitly enabled for local development. With shared authentication enabled and neither TLS nor that option configured, SMTP remains closed to unauthenticated submissions. HTTP service credentials are accepted over TLS or a direct loopback connection, or over remote HTTP when `--allow-insecure-http` is enabled. Forwarded headers alone do not establish a trusted connection.

In shared mode, SMTP and webhook capture reject bodies over 10 MiB; SendGrid uses the existing 10 MiB limit and SMS requests are limited to 1 MiB. SMTP command and authentication lines are limited to 16 KiB including the line ending in both modes; an oversized line is rejected and the connection is closed. This command limit is separate from message-body limits.

After a fully received SMTP message is rejected, the listener clears its sender, recipients and message data. A client can begin a new transaction on the same connection without reauthenticating. After a message exceeds a configured SMTP body limit, the listener continues reading up to 1 MiB of additional wire data for at most 15 seconds from detecting the overflow. If it receives the ending marker within that budget, it returns `552` and the connection can be reused. Otherwise it attempts a `552` response for up to two seconds and closes the connection. If an upload is interrupted before its ending marker, the listener also closes the connection instead of interpreting remaining message bytes as commands. The drain budget applies only after a configured body limit is exceeded; the standalone listener has no default body-size limit. This describes listener state; it cannot undo a standalone relay or forward that has already occurred. See [SMTP drain checks](docs/sprints/smtp-data-drain-verification.md).

SMTP clients can schedule a local capture by supplying one `X-Mailgun-Deliver-By` header with an RFC email date and a numeric time-zone offset or UT, UTC or GMT. Omitted or past dates capture immediately; a future time may be at most seven days away. Repeated or invalid dates receive SMTP `550`; a full queue receives `452`. A successful future submission returns `250` with the local queue ID, not proof of external delivery. The original header and message content remain in the database and backups. In standalone mode, future requests are rejected before contacting a configured automatic relay or forwarder; immediate requests retain the existing behavior. If standalone duplicate-ID suppression is enabled at submission, it remains attached to that scheduled capture and is checked when the queue releases it. Other email scheduling formats are not covered by this header. See [SMTP scheduling verification](docs/sprints/smtp-scheduled-capture.md) for recovery and compatibility limits.

SMTP clients can also use one `X-SMTPAPI` JSON object with `send_at` or `send_each_at` integer Unix seconds, up to 72 hours ahead. `send_each_at` has one timestamp per selected recipient. An optional `to` array selects recipients in its given order and replaces the SMTP envelope list for local expansion; without it, `send_each_at` uses the envelope recipients in their original order. Past times capture immediately. Do not combine `send_at` and `send_each_at`, or combine either with `X-Mailgun-Deliver-By`. An expanded request can also use the date header when no `X-SMTPAPI` time is present.

Expanded requests create separate local captures. Each has its own To header; the routing list and Bcc header are removed from raw captures, while unrelated blind-copy metadata remains visible in the inbox. Original Cc addresses that match a selected recipient and `Resent-To`, `Resent-Cc` or `Resent-Bcc` are rejected. Sender-supplied message bodies and unrelated headers are not sanitized of addresses. The configured SMTP recipient policy applies to every selected address. The recipient count is limited by the configured SMTP maximum and the 1,000-message batch maximum; combined expanded data is limited to 32 MiB. Immediate captures and one pending queue entry are committed together. The queue displays the remaining recipient count and next time; canceling an individual entry removes all its remaining recipients. Standalone duplicate-ID suppression is decided for the whole transaction and retains the setting at acceptance. An `X-SMTPAPI` `batch_id` associates the transaction with the shared batch controls; canceled recipients are discarded as they become due, and paused recipients expire 72 hours after their due time. Later recipients remain eligible for resumption. Expanded or batch-associated requests are rejected when standalone automatic relay or forwarding is configured. Other unsupported transformations remain rejected. See [SMTP recipient scheduling verification](docs/sprints/smtp-api-recipient-scheduling.md) and the [batch scheduling workflow](docs/sprints/scheduled-email-batch-workflow.md).

The same header can include `sub`, an object whose literal tag keys each map to one string per selected recipient. DevLab substitutes those values in the subject, text and HTML bodies, and `unique_args` values. A `sub` object without `to` uses the SMTP envelope order; it can be combined with the supported scheduling fields. Replacements are one-pass and longest-tag-first. HTML replacements are literal and are not automatically escaped. Keys are limited to 550 per recipient, the input and rendered event header to 32 KiB, and the complete expanded transaction to 32 MiB. Invalid values, unsafe rendered subjects and unsupported personalized MIME are rejected before capture. Attachments and unrelated headers are not substituted, and the private substitution map is removed from captured headers. Existing signatures may become invalid after personalization. Representable event arguments also appear in the shared application-metadata details and search. See [SMTP substitution verification](docs/sprints/smtp-substitutions-workflow.md).

SMTP `unique_args` string fields join the other supported application metadata in new captures. For expanded batches, each capture uses its own substituted values. Metadata keys are case-sensitive after any header-specific normalization; a key conflict, invalid text or a combined JSON representation above 10 KiB makes the complete metadata map unavailable and shows a warning while retaining the raw capture. With substitutions, non-object or non-string arguments remain a rejected SMTP request. The 32 MiB expanded-batch limit reserves existing capture data first; if an optional metadata copy cannot fit, that capture shows the same warning. Scheduled queue byte and count limits still apply to the stored payload, including metadata, and can reject a full queue. Existing captures are not backfilled. See [SMTP event metadata verification](docs/sprints/smtp-event-metadata-workflow.md).

An SMTP client can send one `X-Mailgun-Recipient-Variables` JSON header, folded between JSON members when needed, or the supported top-level variable container to personalize individual captures for its SMTP envelope recipients. The existing `%recipient%`, `%recipient_email%`, `%recipient_name%` and `%recipient.key%` substitutions apply to supported MIME headers and text/HTML parts. An ordinary SMTP envelope contains addresses without display names, so `%recipient_name%` is normally empty. Attachments are not substituted, and private recipient-variable input is removed from the captures. Supported application metadata and event arguments are personalized as JSON and use the existing metadata and tag controls. Each variable source is limited to 1 MiB; the SMTP recipient policy, 1,000-recipient storage maximum and 32 MiB expanded-batch limit apply. A missing referenced variable, unknown map recipient or conflicting `X-SMTPAPI` recipient expansion is rejected before capture. Either supported global SMTP schedule can queue the batch, and the queue's existing count and byte limits apply. A Cc or Bcc address that is also an individualized envelope recipient, Resent recipient headers, nested variable containers, and standalone relay or forwarding with this workflow are rejected. Sender-supplied body text and unrelated headers are not redacted. See [container verification](docs/sprints/mime-variable-container-workflow.md) and [SMTP recipient-variable verification](docs/sprints/smtp-recipient-variables-workflow.md).

For messages with multiple SMTP envelope recipients or expanded SMTP routing, DevLab's own new `Received` trace omits the optional `for` recipient to avoid exposing the original envelope in individual captures. Existing sender-supplied trace headers are preserved. Ordinary single-recipient traces retain their existing `for` field.

An SMTP message can supply one application tag in the `X-PM-Tag` header. New captures show the tag in the existing inbox controls and support exact filtering. DevLab accepts up to 1,000 Unicode code points and 4,000 UTF-8 bytes; an encoded header is limited to 32 KiB before decoding. An empty header means no tag. If the message contains multiple tag headers or a value cannot be represented, the message is still captured, no `X-PM-Tag` value is selected, and its detail shows a warning. Independently valid categories can still be added. The original headers remain in the raw email. See [SMTP tag checks](docs/sprints/smtp-application-tags-verification.md) for behavior and limits.

New SMTP captures also recognize one UTF-8 `X-SMTPAPI` JSON header with either `{"category":"example"}` or `{"category":["example","another"]}`. Categories use the same case-sensitive tag controls, with up to 20 distinct tags and 16,000 UTF-8 bytes in total. Exact duplicates across `X-PM-Tag` and the category list are merged. A malformed, repeated, ambiguous or over-32-KiB `X-SMTPAPI` object is rejected with SMTP `550`, so routing or scheduling instructions cannot be silently ignored. If a valid object contains an unrepresentable category value, the message remains capturable and its detail shows a warning. A separately valid `X-PM-Tag` remains available; if the combined tags exceed the shared limit, it is kept and the categories are omitted. Categories from a valid header can likewise be kept when `X-PM-Tag` is invalid. Original headers remain available for ordinary captures; expanded captures retain only the supported category and event arguments from this header. Older captures are not backfilled. See [SMTP category checks](docs/sprints/smtp-category-tags-verification.md) and the later [SMTP recipient scheduling workflow](docs/sprints/smtp-api-recipient-scheduling.md).

SMTP clients can also supply up to 10 `X-Mailgun-Tag` headers. Their MIME-decoded values appear in the same tag controls and exact search; exact duplicates across tag sources are merged. Invalid or excessive header values leave other valid tags intact and show the existing incomplete-tags warning. The original headers remain in the raw email, and older captures are not backfilled. See [repeated SMTP tag checks](docs/sprints/smtp-repeated-tags-verification.md).

Prebuilt MIME uploads also recognize these headers in DevLab, including after recipient-variable personalization. Form tags take priority if combined tags exceed local limits; invalid or excessive header values leave the form tags intact and show the existing warning. This local convenience does not imply identical external-provider HTTP behavior. See [MIME header tag checks](docs/sprints/mime-header-tags-verification.md).

Email parsing accepts at most 1,000 MIME parts in total, including nested multipart containers but excluding the root, in both standalone and workspace modes. SMTP rejects a message over that limit with a permanent `554` response; the SendGrid-compatible endpoint returns HTTP 400. An older stored email over the limit cannot be previewed, inspected for attachments, or reindexed; its original source remains available through the authorized raw-email download, including the scoped inbox's recovery link. The limit bounds part count, not all memory or CPU use across concurrent messages. When standalone SMTP relay or forwarding is enabled, the message is checked before forwarding and parsed again when stored.

The scoped inbox shows available recipients in email rows and sender, recipient, Cc, Bcc and reply-to details in the selected message. An empty channel offers a shortcut to the current environment's connection guide. For new SMTP captures, Bcc can include envelope recipients absent from the original message headers; recipients missing from older captures cannot be recovered from the message alone. Attachments and embedded files are listed separately and served as scoped downloads. Legacy mailbox attachments can still display inline, but their response is sandboxed and cannot load remote resources.

The scoped project inbox groups **Preview**, **Plain text**, **HTML source**, **Headers**, **Web addresses**, and **HTML check** in one view selector; unavailable HTML views are omitted for text-only messages. A slow inspection can be canceled by selecting another view, and a failed inspection can be retried. Preview supports inline styling, `data:` images, and uniquely identified `cid:` images referenced by an `<img src>` element. Supported CID parts are PNG, JPEG, GIF, BMP and static WebP; SVG and animated WebP remain downloadable but are not rendered. CID references in CSS, `srcset` and background attributes are not resolved. The preview blocks external resources, links, forms, scripts and nested frames.

**Web addresses** also detects HTTP(S) candidates in responsive image sources, common HTML background attributes, and `url()` values in embedded styles and style attributes. It does not contact the addresses, choose a responsive image, or fetch external stylesheets. The existing incomplete-scan indicator also appears when malformed embedded CSS cannot be fully inspected. Relative URLs, CSS string-form imports and other CSS forms are not resolved. See [embedded-address checks](docs/sprints/email-embedded-addresses-verification.md).

CID previews load at most 16 parts, with limits of 2 MiB per part, 5 MiB in total and a 10-second loading timeout. The server also rejects images with a declared canvas above 20 million pixels and static WebP frames that do not match their canvas. This is not a complete limit on every animated frame or the memory used by browser decoders. Missing, ambiguous, unsupported, inaccessible and oversized parts show an unavailable-image notice. HTML over one million UTF-16 code units remains available as source or as a raw download, but is not rendered. When the parser generated text from an HTML-only message, the text view says so; it is not the sender's original text alternative. A browser preview is not a substitute for testing in specific email clients.

Attachment names using supported RFC 2231 character sets, including ISO-8859-1 and Windows-1252, are decoded when messages are inspected and indexed. Existing captured emails are decoded when opened. To add newly recognized filenames to the search index for older messages, stop the instance and run `messagepit reindex /path/to/messagepit.db` against its database.

New email captures index both their plain-text and rendered HTML text, so an inbox search can find content present in either alternative. Existing captures keep their previous index until the same stopped-instance reindex command is run. After reindexing, searches, exclusions and standalone bulk actions can match messages based on either alternative; the extra indexed text is also retained in the database and its backups. This does not change the original message or which body is shown in the preview. See [alternative search checks](docs/sprints/email-alternative-search-verification.md).

When a message contains repeated To, Cc or Bcc fields, the inbox combines their readable recipients for inspection and search. Older messages whose recipients come from MIME headers show these fields when opened; their saved summaries and search indexes can be updated with the same stopped-instance reindex command. Captures with separately stored Bcc recipients keep that explicit list. Malformed address fields can still be omitted from the parsed view. See [repeated-recipient checks](docs/sprints/email-repeated-recipient-headers-verification.md).

Legacy image thumbnails support JPEG, PNG, GIF, BMP and WebP, using the first or default frame for animations. Images over 20 million pixels, invalid images and unsupported formats such as TIFF show a blank thumbnail; the original attachment remains available. JPEG EXIF and bounded PNG `eXIf` orientation are applied; orientation metadata in other formats is not. The pixel limit does not cap total memory across concurrent requests. See [PNG orientation checks](docs/sprints/png-thumbnail-orientation-verification.md).

The legacy HTML preview at `/view/{id}.html` blocks forms and message-provided scripts. Embedded previews retain the generated resize helper, and authenticated inline images continue to load. The preview retains the application's origin and can load remote images; preserve both Content Security Policy response headers through any proxy. See the [local content-safety evidence](docs/sprints/content-safety-verification.md) for the tested browsers and remaining limits.

In shared mode, SMTP protocol log details are redacted and SMTP client errors are not sent through legacy instance-wide broadcasts. Selected scoped capture logs omit message details; broader log redaction is still under review. Standalone verbose logging can include message details.

Scoped captures do not trigger legacy instance-wide broadcasts, tags, forwarding, relay, or legacy callbacks. Explicitly approved SMS and email callbacks can be enabled as described above. The project inbox receives environment-scoped live change notifications and refreshes its list; while inspecting a record or viewing a later page, it offers a refresh button instead. Notifications contain no message content, and access is rechecked throughout the connection. Live notifications are local to one MIM DevLab process; reconnecting refreshes the list. Environment administrators can optionally set an age limit from one hour to 365 days; a background task removes older email, SMS, and webhook records in bounded batches. Cleanup is disabled by default. With shared authentication enabled, the existing instance-wide mailbox limits apply to the legacy environment only.

System administrators can view recent sign-ins, sign-outs, and authenticated management actions in the project workspace or through `GET /api/v1/audit`. Audit entries omit request bodies and token secrets. Recording is best effort and occurs separately from the action; failed sign-ins and individual capture requests are not currently recorded, and the log is not tamper-evident.

### Optional AI assistance

Enable either local accounts or an open workspace. In **Settings → AI providers**, a system administrator can add OpenAI-compatible local or API providers and approve their model IDs. Add more than one model or provider as needed, then save. Saving checks the settings without connecting to a provider; it does not establish that the model is available. Removing every provider and saving disables managed AI. In an open workspace, everyone who can reach the instance has administrator access.

For a provider that needs a key, set an `MP_AI_KEY_…` environment variable on the server before saving, then enter only that variable's name in the settings form. Do not enter the key value. Changing the server's environment requires a restart. An invalid or missing credential makes managed AI unavailable while capture and other workspace functions remain available. When using containers, `127.0.0.1` refers to the DevLab container, not the host.

Alternatively, an operator can approve providers in a JSON file and set `MP_AI_PROVIDERS_FILE` (or `--ai-providers-file`) to its path. File or legacy single-model settings take precedence over in-product settings and appear read-only in the UI. For example, replace the model IDs and URLs below with those available in your environment:

```json
{
  "providers": [
    {
      "id": "internal",
      "name": "Internal AI",
      "type": "api",
      "base_url": "https://ai.example/v1",
      "api_key_env": "MP_AI_KEY_INTERNAL",
      "models": [{ "id": "approved-model", "name": "Approved model" }]
    },
    {
      "id": "local",
      "name": "Local AI",
      "type": "local",
      "base_url": "http://127.0.0.1:11434/v1",
      "models": [{ "id": "local-model", "name": "Local model" }]
    }
  ]
}
```

Keep the file administrator-controlled. If `api_key_env` is present, supply that `MP_AI_KEY_` environment variable through your secret-management mechanism; its value is never returned to users. Omit `api_key_env` when a provider needs no key. HTTPS uses certificate verification. HTTP is available for loopback providers by default; for an HTTP provider on another host, set `"allow_insecure_http": true` on that provider. A local model running on the container host can use its reachable host address, such as `host.docker.internal`, with that setting. For single-model configuration, use `MP_AI_ALLOW_INSECURE_HTTP=true` instead. Captured content and any API key are unencrypted over HTTP. Redirects are refused. The supplied MIM vLLM service can be configured as an `api` provider using its `/v1` URL and an approved model ID from `/v1/models`.

The optional `disable_thinking: true` model setting sends a vLLM-specific chat-template option; enable it only for a compatible model that needs it. Invalid, ambiguous or unreadable operator-managed file configuration stops startup. The existing `MP_AI_BASE_URL`, `MP_AI_MODEL` and optional `MP_AI_API_KEY` settings still configure a single model, but cannot be combined with a provider file.

The administrator settings API uses a revision to prevent one edit from silently overwriting another. If an AI request is active in the same process, saving returns a temporary error; retry when it finishes. Run one DevLab process per database: coordination between multiple processes sharing a database has not been established. The settings and approved model list do not provide per-project model policies or automatic model discovery.

The project inbox shows approved provider and model choices when configured. It shows the selected destination and what will be sent before the user requests a summary or test ideas. The selected email body and subject, SMS body, or webhook method, path and body are sent; attachments, SMS media URLs, webhook headers and query strings are excluded. Selected input is limited to its first 16 KiB, and the inbox and API report when a result is based on truncated input. Summaries and test ideas over 32 KiB are rejected with an error rather than displayed. Captured data may contain sensitive information. AI responses can be inaccurate, and suggested tests must be reviewed; the platform does not run them automatically. Data is not sent to AI automatically.

The server rechecks access and ownership immediately before sending a selected capture and again before returning a model result. Access can change after either check, and content already sent to a provider cannot be recalled. The inbox offers **Cancel AI request** while waiting; selecting another capture, changing the environment or leaving the inbox also cancels its pending request. Signing out or canceling stops an in-progress model request on a best-effort basis; the provider may continue processing content it has already received.

Each process accepts at most four concurrent scoped AI requests across users, models and both actions, including capture preparation. Additional requests are not queued: authorized callers receive HTTP 503 with `Retry-After: 1`, and can retry when capacity is available. The provider HTTP request has a 30-second timeout. This limit is per process; it is not a per-user rate limit, a fairness guarantee or a shared limit across multiple instances. A provider may continue work after a canceled connection.

For an authorized capture, `POST /api/v1/environments/{environment}/{messages|sms|webhooks}/{record}/test-ideas` accepts `{"provider":"approved-provider-id","model":"approved-model-id"}` and returns an `ideas` text field. This endpoint uses the same project access and provider restrictions as summaries.

### Groups

Local administrators can create groups and manage members under **Settings → Groups and members**. Other users can see only their own groups. Group membership does not grant project access.

## API

Open the API documentation from the workspace header or at [http://localhost:8025/api/v1/](http://localhost:8025/api/v1/). It covers the legacy API and selected scoped project, capture, verification-code, credential and AI workflows; some administrative and advanced scoped routes are still documented only below. In local-account mode, the page is available to signed-in users and the API continues to enforce their project and environment permissions.

With shared authentication enabled, `GET /api/v1/me` returns the current identity, and `/api/v1/groups` provides group listing and administrator-only creation. Administrators can delete `/api/v1/groups/{id}` and add or remove members with `/api/v1/groups/{id}/members`. Group members can list their own group's members.

Project metadata is available through `/api/v1/groups/{id}/projects`, and explicit viewer, developer, or administrator grants can be managed through `/api/v1/projects/{id}/members`. Project environments are available through `/api/v1/projects/{id}/environments`. Within an authorized environment, use `/api/v1/environments/{env}/messages`, `/sms`, or `/webhooks` to list records; append a record ID to inspect it. Email raw content, headers, detected web addresses, HTML checks, and attachments are available under `/messages/{id}/raw`, `/headers`, `/links`, `/html-check`, and `/part/{partID}`. The `/links` route does not contact destinations; it returns up to 200 detected HTTP(S) addresses and reports incomplete scans when a source exceeds 1 MiB or more than 200 distinct addresses are detected. The related `/part/{partID}/preview` endpoint serves eligible, size-checked CID image parts as protected, non-cacheable downloads; it rechecks access before responding. A webhook's original body is available at `/webhooks/{id}/body`; the standalone equivalent is `/api/v1/webhook/{id}/body`. Both return a non-cacheable binary attachment. Add `?query=...` to search: email supports existing search filters, SMS searches addresses and body, and webhook search includes permitted request headers and the full body. Scoped searches treat `%`, `_` and backslashes in search text as literal characters; standalone search retains its previous wildcard behavior.

The scoped email detail response includes `TextIsGenerated`, which is true when the parser generated a nonempty text body from HTML. The legacy message response is unchanged.

Under **Settings → Integration**, the connection guide shows the selected environment ID and API base, explains the supported authentication methods, and points project administrators to service credentials. Capture listener addresses and TLS settings depend on the deployment and must be supplied by its administrator.

### Connecting an application over SMTP

Applications with compatible runtime mail settings can use `MAIL_MAILER=smtp` and point `MAIL_HOST` and `MAIL_PORT` at the DevLab SMTP listener. In open mode, omit the username and password. With local accounts enabled, use an environment-scoped developer credential as described above. A populated `MAIL_URL` can take precedence over separate settings; in the tested client, an explicitly empty URL also failed.

The tested mail client used plaintext when its server did not advertise STARTTLS, even with `MAIL_ENCRYPTION=tls`. When STARTTLS is required, configure the DevLab listener to require it, make its certificate trusted by the client, and use its supported setting to require TLS. The tested client accepts a `MAIL_URL` with `?require_tls=1`; an authenticated URL has the form `smtp://mpt_<credential-id>:<url-encoded-credential>@<smtp-host>:<port>?require_tls=1`. Do not commit that URL: it contains the credential. Other clients and versions need their own verification.

If the application caches configuration, refresh it after changing mail settings and restart long-running queue workers. The cache can contain mail credentials and must be protected. The [SMTP client verification](docs/sprints/senaei-smtp-verification.md) records the tested source, observed cache failure and remaining deployment limits.

`GET /api/v1/environments/{env}/events` upgrades to a WebSocket that sends `changed` after captures or deletions in the authorized environment. Clients fetch data separately through scoped APIs; the connection closes when access expires or is revoked.

`GET /api/v1/environments/{env}/search?query=...` searches all three channels at once and returns counts plus the first 20 matches per channel. The project workspace offers the same cross-channel search under **All**, with buttons to load further matches from each channel.

Scoped email address filters (`from:`, `to:`, `cc:`, `bcc:`, `reply-to:` and `addressed:`) match ASCII letters without regard to case; non-ASCII letters must match the case stored in the captured address or display name. For example, `from:ÉLODIE` can find `Élodie`, but `from:élodie` cannot. The same non-ASCII case limit applies to `subject:`. Unqualified email text search uses a separately lowercased index and may therefore differ. Address filters use existing stored metadata without reindexing; addresses absent from an older capture cannot be recovered by this change. Standalone search retains its previous behavior. See [Unicode address-filter checks](docs/sprints/scoped-unicode-address-search-verification.md).

For a stable forward position in a channel, send `cursor=` on the first request to `/api/v1/environments/{env}/{messages|sms|webhooks}`. If `next_cursor` is nonempty, send it on the next request with the same environment, channel, query and timezone. The optional `limit` is 1–100 (50 by default). Do not combine `cursor` with `start` or `before`. A combined search includes a `next_cursor` in each channel that has more matches; pass it to that channel's endpoint. The cursor is a position, not a credential; every request still checks access. Existing `start`/`limit` requests retain offset pagination.

Scoped SQLite searches read each page and its total from one database snapshot. A combined-search response uses the same snapshot for all three channels. Continuation pages use new snapshots: later inserts after the saved position, deletions, changed matching data and navigating back can change the results. Counts are from the latest response, not a fixed total for the whole browsing session. The test-run timeline uses the same forward-pagination approach; its legacy offset API remains available.

In local-account mode, the server rechecks the session and project access or the environment service token before returning channel lists, searches, and combined-search responses. It also rechecks record ownership before returning an individual capture, email download, HTML check, or delivery simulation. HTML checks recheck access before fetching remote stylesheets and stop a fetch when the request is canceled or the user signs out. Access changes after the final check can still race with a response already being sent.

Developers and project administrators can delete an individual record with `DELETE /api/v1/environments/{env}/{messages|sms|webhooks}/{id}`. Administrators can set `PUT /api/v1/environments/{env}/retention` with `{"max_age_seconds":3600}` or set it to zero to disable automatic cleanup.

The legacy `--max` and `--max-age` email cleanup selects candidates and deletes them in the same SQLite transaction or standalone rqlite batch. The count limit selects the oldest excess messages first, up to 5,000 per run; an age limit can select additional expired messages. In workspace mode these legacy limits apply only to the default legacy environment; other environments use their own retention policies. A conflicting SQLite write can cause a cleanup attempt to fail and be retried on a later scheduled run. A lost rqlite response can leave the outcome uncertain.

The legacy instance-wide `DELETE /api/v1/messages` endpoint accepts `{"IDs":["message-id"]}` to delete selected emails. For compatibility, an empty body, `{}` or `{"IDs":[]}` deletes all emails in the instance; in shared mode this endpoint is restricted to system administrators. Malformed JSON, unknown or duplicate fields, a null `IDs` value or array entry, and multiple JSON values return HTTP 400 without deleting messages. This stricter validation can require changes to clients that previously sent extra fields.

For a test that produces several messages, include the same `X-MessagePit-Correlation-ID` header on SMTP email, SendGrid, Twilio, and webhook requests. IDs may contain up to 128 letters, digits, `.`, `_`, `-`, or `:`. `GET /api/v1/environments/{env}/correlations/{id}` returns up to 100 related record IDs and kinds from that environment, which can then be inspected through the scoped APIs. Every response includes `next_cursor`; pass each nonempty value as `?cursor=...` until it is empty. The optional `limit` is 1–100 and defaults to 100. Cursors are opaque; each page remains scoped to the requested environment and correlation ID. Pages are not a snapshot: captures inserted or deleted while paging can change the result. Records with the same capture time are ordered by kind and ID; the default response previously used ID order for ties. Responses are marked `no-store`.

In the project workspace, select **Test run** and enter the correlation ID to see related email, SMS, and webhooks together. Select a capture to inspect it. The timeline is also available at `GET /api/v1/environments/{env}/correlations/{id}/timeline`. Use `?cursor=&limit=50` for the first page and pass each nonempty `next_cursor` in the next request; the limit is 1–50 (20 by default). The cursor is bound to the selected environment and test run and remains usable if its anchor is deleted. It is a position, not an authorization credential or a snapshot: newer captures appear after refreshing from the first page, and other concurrent changes can affect later pages and totals. The older zero-based `start` parameter remains supported without `cursor`. Both timeline and ID-only reads recheck access and the returned records' ownership before responding; changes after the final check cannot be recalled.

The included `scripts/assert-captures.sh` waits for a correlated workflow and asserts minimum capture counts, optional content expectations, and optional channel absence. It requires `curl`, `jq`, `MESSAGEPIT_URL`, `MESSAGEPIT_ENVIRONMENT_ID`, and `MESSAGEPIT_CORRELATION_ID`. In local-account mode, also supply a short-lived viewer or developer `MESSAGEPIT_TOKEN`; omit it for an open workspace:

```sh
MESSAGEPIT_EXPECT_EMAILS=1 MESSAGEPIT_EXPECT_SMS=1 MESSAGEPIT_WAIT_SECONDS=60 \
  bash scripts/assert-captures.sh
```

Set `MESSAGEPIT_EXPECT_WEBHOOKS` to include webhook captures. The default is one email, no SMS or webhooks, and a 30-second wait. Counts are minimums: zero means no minimum, not an assertion that a channel is empty. The helper processes correlation pages until it finds the requested captures or completes the scan. Each channel's expected count can be 0–1,000,000; the wait can be 0–300 seconds. Scans share a total deadline of the wait plus ten seconds and an 8 MiB budget for encoded ID keys and cursor text; process memory can be higher. Large or content-filtered runs can still be incomplete. A positive assertion can pass from valid records observed; if expectations are unmet and the scan is incomplete, it fails instead of treating missing pages as empty. With an older server that does not support paging, a full 100-record response is treated as incomplete.

To check that a channel has no captures for the correlation ID, set `MESSAGEPIT_EXPECT_NO_EMAILS=1`, `MESSAGEPIT_EXPECT_NO_SMS=1`, or `MESSAGEPIT_EXPECT_NO_WEBHOOKS=1`. For example, this waits five seconds for an email while checking that no SMS is captured:

```sh
MESSAGEPIT_EXPECT_EMAIL_SUBJECT='Welcome' MESSAGEPIT_EXPECT_NO_SMS=1 \
  MESSAGEPIT_WAIT_SECONDS=5 bash scripts/assert-captures.sh
```

The helper polls approximately once per second. For absence checks it first creates an environment- and identity-scoped observation, then reads it again after the full wait. The observation records channel presence at creation and every subsequent committed capture, even if that capture is deleted before the next poll. The observation window starts when the server creates it and ends at the final successful observation read; a capture deleted before creation or committed after that read is outside the window. A wait of zero checks the interval between creation and the final read. Use a unique correlation ID for each test and ensure the application includes it at ingestion. Presence and absence cannot be required for the same channel. `MESSAGEPIT_EXPECT_NO_EMAILS=1` changes the default email minimum to zero unless an explicit minimum is supplied.

Absence checks require the observation API in this version of MIM DevLab; an older or unavailable server causes a failure rather than a polling-only result. Observations contain channel flags and scope metadata, not message bodies or OTPs. They expire after ten minutes, are limited to 64 per environment and 1,024 per database, and are normally deleted by the helper. A failed cleanup makes the helper fail; expired observations are also cleaned up by the server. A restart invalidates existing observations, so a test that spans a restart fails instead of claiming absence. Requests routed to another application process can likewise fail because observations are tied to a process; this is not a high-availability contract. Restore the database with the service stopped and restart it before running tests. The wait assumes a stable clock on the CI runner. Positive-only checks remain compatible with older servers, subject to their pagination limits.

An authorized environment reader can use this API directly: `POST /api/v1/environments/{env}/correlations/{id}/observations` creates an observation without a request body and returns its ID, `expires_at` in Unix milliseconds, and Boolean `email`, `sms` and `webhooks` flags. `GET` and `DELETE` on the same path followed by `/{observation-id}` read or remove it. In local-account mode, only the creating user or service identity can access it. In open mode, callers share one identity and can access an observation if they know its ID. A read of a missing, expired, differently scoped or pre-restart observation returns 404; capacity exhaustion returns 503. Deletion also accepts the creator's expired or pre-restart observation for cleanup. Responses are marked `no-store`.

Use the optional expectations below to require matching content. When several expectations are given for one channel, all must match the same record, and that channel's minimum applies to matching records. An expectation with a minimum of zero requires at least one match. Empty expectations are ignored.

| Environment variable | Match |
| --- | --- |
| `MESSAGEPIT_EXPECT_EMAIL_SUBJECT` | Email subject contains this text. |
| `MESSAGEPIT_EXPECT_EMAIL_BODY` | Email text or HTML body contains this text. |
| `MESSAGEPIT_EXPECT_EMAIL_TO` | An address in the email To list matches, ignoring case. |
| `MESSAGEPIT_EXPECT_SMS_BODY` | SMS body contains this text. |
| `MESSAGEPIT_EXPECT_SMS_TO` | SMS recipient matches this number exactly. |
| `MESSAGEPIT_EXPECT_WEBHOOK_METHOD` | Webhook method matches, ignoring case. |
| `MESSAGEPIT_EXPECT_WEBHOOK_PATH` | Webhook path matches exactly. |
| `MESSAGEPIT_EXPECT_WEBHOOK_BODY` | Webhook body contains this text. |

For example:

```sh
MESSAGEPIT_EXPECT_EMAIL_SUBJECT='Welcome' MESSAGEPIT_EXPECT_EMAIL_TO='tester@example.com' \
  MESSAGEPIT_EXPECT_SMS_BODY='verification code' MESSAGEPIT_WAIT_SECONDS=60 \
  bash scripts/assert-captures.sh
```

Substring matching is case-sensitive. Expectations are limited to 1024 characters each. The helper prints neither captured content nor the credential. It receives a token from the job environment, removes it from child-process environments, and passes it to curl through standard input rather than command arguments. It accepts HTTPS and HTTP URLs. To send a credential over remote HTTP, explicitly set `MESSAGEPIT_ALLOW_INSECURE_HTTP=1` in the job and enable remote HTTP credentials on the server; the credential and captures are then unencrypted. HTTPS certificate verification remains enabled. Store any token as a masked CI variable and pass the correlation ID to the application under test.

For content filters, each fetched capture must be a single JSON object with an `ID` matching the indexed record. Observation creation and read responses must also contain a single JSON object. Invalid responses are reported as execution errors. If an observation creation response does not identify exactly one observation, the helper cannot safely delete it; the server's expiration still applies.

Set `MESSAGEPIT_JUNIT_REPORT` to an XML file path to write one JUnit test result for the entire assertion run. The parent directory must already exist and be writable. The report records a pass, unmet or forbidden expectations, or an execution/cleanup error using fixed text; it does not include captures, filters, OTPs, environment or correlation IDs, or credentials. `MESSAGEPIT_JUNIT_NAME` optionally sets the test name using 1–64 ASCII letters, digits, `.`, `_` or `-`. Its value is visible in the report, so use a non-sensitive name. Give separate checks distinct names: GitLab may ignore duplicate test names.

The helper replaces an existing regular report file, writes files with owner-only permissions, and refuses symlink or directory targets. It first writes an error result, then replaces it with the final result after observation cleanup. A failed report write makes the command fail; if the file cannot be replaced, an older file may remain, so use a fresh, dedicated path per run and do not share it between concurrent checks. On normal termination the helper attempts observation cleanup; a process killed before it can clean up relies on observation expiry.

For example, after the application has sent messages with the test correlation ID, a GitLab job can run the helper and publish its report. Check out MIM DevLab or provide a trusted, versioned copy of the helper to the job; application source changes are not required. Provide the URL, environment ID, correlation ID, and a service token when local accounts are enabled through the job's existing configuration, and make Bash, curl and jq available in the job image:

```yaml
capture-check:
  stage: test
  script:
    - mkdir -p test-results
    - MESSAGEPIT_JUNIT_REPORT=test-results/capture.xml MESSAGEPIT_JUNIT_NAME=signup-capture bash scripts/assert-captures.sh
  artifacts:
    when: always
    reports:
      junit: test-results/capture.xml
```

JUnit reports display the result but do not determine the job's status; the helper exits nonzero on failure. See [GitLab's unit test report documentation](https://docs.gitlab.com/ci/testing/unit_test_reports/) for artifact and naming requirements.

### Standalone CI helper image

The optional helper image packages the same assertion script with Bash, curl, jq and CA certificates. It has no custom entrypoint, so a GitLab Docker executor can supply its shell, and it runs as UID/GID `65532:65532` by default. Build it from the MIM DevLab checkout:

```sh
docker build -f Dockerfile.ci-helper -t mim-devlab-ci-helper:local .
# Or with Podman, explicitly select the helper's restricted build context:
podman build --ignorefile Dockerfile.ci-helper.dockerignore -f Dockerfile.ci-helper -t mim-devlab-ci-helper:local .
```

These commands build for the host architecture; build the architecture used by your runner. The local tag is not published automatically. A separate QA pipeline can use the helper against a running application configured at runtime, without changing the application's repository. After the image is placed in a registry accessible to your runner, configure a job to use its approved immutable digest. For example, replace the image placeholder and provide the usual `MESSAGEPIT_*` connection and correlation variables through the job configuration:

```yaml
capture-check:
  stage: test
  image: "registry.example.test/devlab/ci-helper@sha256:<approved-digest>"
  script:
    - mkdir -p test-results
    - export MESSAGEPIT_JUNIT_REPORT="$CI_PROJECT_DIR/test-results/capture.xml"
    - export MESSAGEPIT_JUNIT_NAME=signup-capture
    - mim-devlab-assert-captures
  artifacts:
    when: always
    reports:
      junit: test-results/capture.xml
```

The runner must provide a job workspace writable by the image user and allow its artifact collector to read the resulting owner-only report. For a DevLab endpoint outside the job's own loopback network namespace, use HTTPS; a plain HTTP service hostname is intentionally rejected. For a privately issued test certificate, supply the trusted CA file to the job and set `CURL_CA_BUNDLE` to that file. Do not disable certificate verification. The helper image uses a pinned Alpine base, but its `apk` packages are resolved at build time, so the base pin alone does not make the build reproducible.

`GET` and `POST /api/v1/environments/{env}/tokens` list metadata and issue credentials; `DELETE /api/v1/environments/{env}/tokens/{id}` revokes one. For example, a project administrator can issue a one-hour developer credential with:

```json
{"name":"GitLab CI","role":"developer","ttl_seconds":3600}
```

`GET /api/v1/environments/{env}/{messages|sms}/{id}/otp` retrieves a 4–10 digit verification code from an authorized email or SMS. ASCII, Arabic-Indic and Eastern Arabic-Indic digits are returned as ASCII, preserving leading zeroes. It returns 404 when no code is found, 409 when different codes are present, and 422 when unsupported digits or a detected unsupported format prevent verification. The supported labels are English `OTP`, `HOTP`, `TOTP`, `one-time` or `one time`, `verification code`, `security code`, `passcode`, and Arabic `رمز التحقق`, `رمز التأكيد`, `رمز الدخول`, `رمز المصادقة` and `رمز الأمان`. Labels must not be embedded in another word or identifier; compact forms such as `OTP1234` and selected attached Arabic prefixes such as `برمز التحقق` are supported. When an email subject identifies an OTP, such as `one-time password`, a `following code` instruction in the body is also recognized; the word `one-time` or that generic phrase alone is not enough. See [Arabic label checks](docs/sprints/arabic-otp-labels-verification.md).

The four newer Arabic labels require a recognized connection to the number, such as `رمز الدخول: 123456`, `رمز الدخول الخاص بك هو 123456`, or `رمز التأكيد لمرة واحدة هو 123456`. Other wording may be ignored or reported as unsupported rather than returning an unrelated reference number. Later recognized labels are still examined, and detected alphanumeric or unsupported-digit candidates remain failures. The older `رمز التحقق` and English labels remain more permissive within a statement. All supported labels stop before a line break, semicolon, question or exclamation mark, or a period followed by whitespace, so a later number is not selected from another statement. A code deliberately placed after one of those boundaries may be missed; inspect the original message when needed. See [connector limits](docs/sprints/arabic-otp-connector-verification.md) and [statement-boundary checks](docs/sprints/otp-statement-boundary-verification.md).

For SMS, a final line such as `@example.test #004201` is also recognized, optionally followed by one space and an embedded host prefixed by `@` or `%`. Hosts must use ASCII DNS-shaped labels; schemes, ports, paths, trailing text and a line break after the footer are unsupported. The code follows the same 4–10 digit and digit-script rules. A different labeled code returns 409; malformed footer-like lines, or an out-of-range labeled candidate alongside a valid footer, return 422 rather than a partial result. This conservative check can reject unrelated lines that resemble a footer. Hostnames are not resolved, verified or used to bind a code to an origin; this is capture inspection, not browser autofill or origin verification.

The extractor does not join code fragments or return part of a detected alphanumeric candidate. On the same line, adjacent digit groups separated only by spaces, Unicode format or combining marks, or `-‐‑‒–−/.,:` return 422. This deliberately includes cases that are ambiguous to the parser, such as `OTP: 123456 5 minutes`; check the message itself. A labeled alphanumeric-looking candidate also returns 422, where some versions previously returned 404. Other separators, line breaks, labels and formats are not fully recognized, so the result remains a text heuristic rather than a guarantee that every message format can be interpreted.

For an automated test run, `GET /api/v1/environments/{env}/correlations/{id}/otp?kind=messages` or `?kind=sms` checks correlated captures in the authorized environment. Repeated occurrences of the same normalized code are accepted; different codes return 409. Unsupported decimal digits or detected unsupported formats prevent a successful lookup even when another capture has a supported code; the response is normally 422, though a conflict detected first can return 409. A response of 404 means no matching code was found or the environment is inaccessible. The matching channel is scanned in pages, with a 20-second deadline and up to four concurrent lookups per server. A busy server, incomplete scan, unreadable capture or changed capture set returns 503 and may be retried. Parsing an individual message may finish before cancellation takes effect. Large runs or a busy server may exceed the deadline. Responses are marked `no-store`.

Direct and correlated SMS code lookups inspect stored message bodies regardless of their simulated status, including scheduled or canceled captures. Finding a code does not mean that a message was delivered; scheduled capture notifications follow the separate release behavior described above.

Use a unique correlation ID for each test and wait for its expected capture before retrieving the code. The lookup checks matching capture IDs again before responding; changes between pages or after the final check can still affect the result. Access is also checked again before returning a result. For example, in a CI job with `curl`, `jq`, and a short-lived viewer token in the masked variable `MESSAGEPIT_TOKEN`:

```sh
set -euo pipefail
set +x
MESSAGEPIT_EXPECT_EMAILS=0 MESSAGEPIT_EXPECT_SMS=1 \
  MESSAGEPIT_EXPECT_SMS_BODY='verification code' bash scripts/assert-captures.sh
api="${MESSAGEPIT_URL%/}/api/v1/environments/$MESSAGEPIT_ENVIRONMENT_ID"
code=$(printf 'header = "Authorization: Bearer %s"\n' "$MESSAGEPIT_TOKEN" |
  curl -q --config - --noproxy '*' --proto '=http,https' --fail --silent --show-error \
    --max-time 10 --url "$api/correlations/$MESSAGEPIT_CORRELATION_ID/otp?kind=sms" |
  jq -er '.code')
```

The assertion helper validates the URL and waits for a matching message. Avoid printing the token or code in CI logs. The example connects directly; deployments that require a proxy must configure a trusted proxy for their environment.

`GET /api/v1/environments/{env}/{messages|sms}/{id}/simulation` returns the expected test delivery sequence, including error codes for Twilio magic-number failure scenarios. This is a simulation, and it does not send callbacks.

The included GitLab pipeline builds and tests MIM DevLab without publishing it. Automated exchange of GitLab-issued identities for MIM DevLab credentials is not yet implemented; a project administrator must provision the short-lived credential for a job.

The workspace uses the Ministry of Industry and Mineral Resources logo and colors informed by its [published brand identity](https://www.mim.gov.sa/en/media-center/brand-identity). The website's IBM Plex fonts are used as a practical fallback for the guide's licensed typefaces; formal brand approval and a full accessibility review remain open.

### Appearance

Choose **Light**, **Dark**, or **System** from the Appearance menu in the workspace header or on the sign-in screen. System follows the device's current color preference. The choice is saved in the current browser and synchronized across its open tabs, including the API documentation; it is not shared between devices. The generic offline page follows the device preference.

### Installable app and OTP notifications

MIM DevLab can be installed from a supported browser as a progressive web app. It requires HTTPS, except for browser-supported loopback development origins. The service worker is network-only: it shows a generic offline page and does not cache signed-in pages, captured messages, API responses, or OTPs. On iPhone and iPad, add the app to the Home Screen before enabling Web Push.

Background OTP alerts are optional and require a project workspace, with local accounts or in open mode. An administrator supplies a matching URL-safe base64 VAPID key pair as `MP_WEBPUSH_PUBLIC_KEY` and `MP_WEBPUSH_PRIVATE_KEY`, plus an operator email address or HTTPS contact URL as `MP_WEBPUSH_SUBJECT`. Keep the private key in the deployment's secret store. Incomplete or invalid configuration fails startup. The server sends encrypted, 30-second-lived Web Push payloads only to supported Apple, Google and Mozilla push-service hosts; it blocks redirects and private network addresses.

Generate a new key pair into a protected file without printing the keys. The command refuses to overwrite an existing file:

```sh
messagepit generate-webpush-keys /secure/path/devlab-vapid.json
```

Import the file's `public_key` and `private_key` values into the deployment's secret manager and provide them as the corresponding environment variables. Set `MP_WEBPUSH_SUBJECT` to the responsible operator's email address or HTTPS contact URL. Protect any temporary key file and do not commit it to a repository.

In a project environment, open **OTP notifications** and explicitly enable alerts for the current device. A uniquely identified code from a newly captured email or SMS can appear in a system notification, including on the lock screen. Enabling another environment replaces the previous one for that local session. Disabling attempts both server and device cleanup. If the server cannot be reached, retry; if device cleanup is incomplete, check the device's notification settings. Operating-system notification permissions are managed separately in those settings.

Supported browsers coordinate notification changes between tabs. If another tab is updating the device, wait for it to finish and try again. Browsers without Web Locks can still use notifications, but should change settings in one tab at a time. If an enable request loses its response, the app attempts to disable that subscription and reports an unknown state; retry the status check, then disable and re-enable if the device and server are out of sync. This recovery is best effort, particularly if the original request remains in flight.

Delivery is best effort: subscriptions and their bounded event queues are held in memory; new sends stop at sign-out or session expiry, and subscriptions are lost on a server restart. Open mode creates a separate eight-hour notification session for each browser without requiring sign-in. An alert already accepted by a push service can remain queued for up to 30 seconds. Re-enable after the session ends or the server restarts. Notifications are not a guaranteed audit trail; an event can be missed during an outage or backlog. A previously delivered notification may remain visible until dismissed. Real mobile browser, push-service connectivity and operating-system delivery require separate device testing.

### SQLite backup and restore

Use a persistent `MP_DATABASE` path for data that must survive restarts. SQLite's online backup API or the `sqlite3` `.backup` command creates a consistent backup even when WAL mode is enabled:

```sh
sqlite3 /path/to/messagepit.db ".backup '/secure/backups/messagepit.db'"
```

Store the backup with restricted access: it contains captured messages, access grants, and credential hashes. To restore, stop MIM DevLab, place the backup at a new database path, and start MIM DevLab with `MP_DATABASE` pointing to that file. Browser sessions are not restored and users must sign in again.

SMS endpoints:

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/sms/messages` | List SMS messages |
| GET | `/api/v1/sms/message/{id}` | Get single SMS message |
| PUT | `/api/v1/sms/message/{id}/read` | Mark as read |
| DELETE | `/api/v1/sms/message/{id}` | Delete message |
| DELETE | `/api/v1/sms/messages` | Delete all messages |

## Docker

Build this checkout to run MIM DevLab. The upstream `ghcr.io/coreydaley/messagepit` image is a different image and does not establish that this checkout's features are present.

```bash
docker build -t mim-devlab:local .
```

The build context allowlists source and required static assets, and excludes local environment files, Git metadata, dependencies and prebuilt UI bundles. Files matching an allowed source pattern can still enter the context, so do not place secrets in source files. When adding a build-time source directory or asset, update `.dockerignore` and run the context checks below. The Docker check needs the named image available locally; the Podman engine must already be running. [Build-context evidence](docs/sprints/build-context-verification.md) records the tested scope.

```bash
python3 scripts/verify-build-context.py --engine docker --base-image alpine:3.23.3
python3 scripts/verify-build-context.py --engine podman
```

### docker-compose example

The example below enables full delivery callback support for both SMS and email. The `extra_hosts` entry is required on Linux so `host.docker.internal` resolves to the host machine (Docker Desktop handles this automatically on Mac and Windows).

```yaml
services:
  messagepit:
    image: mim-devlab:local
    restart: always
    extra_hosts:
      - "host.docker.internal:host-gateway"
    ports:
      - "127.0.0.1:1025:1025"   # SMTP
      - "127.0.0.1:8025:8025"   # Web UI
      - "127.0.0.1:8100:8100"   # SendGrid v3 Mail Send stub
      - "127.0.0.1:8200:8200"   # SMS ingest (Twilio-compatible)
      - "127.0.0.1:8300:8300"   # Webhook capture
    environment:
      # SendGrid v3 stub — must match SENDGRID_API_KEY in your app
      MP_SENDGRID_API_KEY: your-sendgrid-api-key
      # Expose SendGrid on all interfaces inside the container
      MP_SENDGRID_BIND_ADDR: "0.0.0.0:8100"

      # Twilio SMS — must match TWILIO_AUTH_TOKEN in your app
      MP_TWILIO_AUTH_TOKEN: your-twilio-auth-token
      # Fallback SMS callback URL (per-request StatusCallback takes priority)
      MP_TWILIO_WEBHOOK_URL: http://host.docker.internal:3000/webhooks/v1/sms
      # Email delivery webhook URL
      MP_EMAIL_WEBHOOK_URL: http://host.docker.internal:3000/webhooks/v1/email
      # ECDSA private key for signing email webhooks (generate with openssl, see above)
      MP_EMAIL_WEBHOOK_SIGNING_KEY: "<base64-encoded SEC1 DER private key>"
    healthcheck:
      test: ["CMD", "/messagepit", "readyz"]
      interval: 10s
      timeout: 5s
      retries: 5
```

## Rails Integration

MIM DevLab supports selected Twilio and SendGrid test workflows with their official gems. Exact provider parity has not been established; verify the endpoints and behavior your application uses.

### Gems

```ruby
# Gemfile
gem "twilio-ruby", "~> 7"
gem "sendgrid-actionmailer"
```

### Environment variables (`.env.development`)

```bash
# SMS
TWILIO_ACCOUNT_SID=test
TWILIO_AUTH_TOKEN=test           # must match MP_TWILIO_AUTH_TOKEN
TWILIO_ACCOUNT_NUMBER=+15550000000
TWILIO_API_URL=http://localhost:8200
# Callback URL must use host.docker.internal so MIM DevLab (in Docker)
# can reach your Rails app running on the host.
TWILIO_STATUS_CALLBACK_URL=http://host.docker.internal:3000/webhooks/v1/sms

# Email
SENDGRID_API_KEY=test            # must match MP_SENDGRID_API_KEY
SENDGRID_API_URL=http://localhost:8100
# PKIX DER base64 public key matching MP_EMAIL_WEBHOOK_SIGNING_KEY
SENDGRID_WEBHOOK_PUBLIC_KEY=<base64-encoded PKIX DER public key>
```

### Action Mailer (`config/environments/development.rb`)

```ruby
config.action_mailer.delivery_method = :sendgrid_actionmailer
config.action_mailer.sendgrid_actionmailer_settings = {
  api_key:               ENV.fetch("SENDGRID_API_KEY", "test"),
  host:                  ENV.fetch("SENDGRID_API_URL", "https://api.sendgrid.com"),
  raise_delivery_errors: true
}
```

### SMS sender

Route `twilio-ruby` to MIM DevLab by rewriting the API base URL. When `TWILIO_API_URL` is not set or equals `https://api.twilio.com` the real Twilio API is used.

```ruby
require "twilio-ruby"

class SmsSender
  def self.call(to:, body:)
    sid      = ENV.fetch("TWILIO_ACCOUNT_SID")
    token    = ENV.fetch("TWILIO_AUTH_TOKEN")
    from     = ENV.fetch("TWILIO_ACCOUNT_NUMBER")
    callback = ENV["TWILIO_STATUS_CALLBACK_URL"]

    client = build_client(sid, token)
    params = { body: body, from: from, to: to }
    params[:status_callback] = callback if callback.present?

    message = client.messages.create(**params)
    { status: "Sent", code: 201, sid: message.sid }
  end

  def self.build_client(sid, token)
    base_url = ENV.fetch("TWILIO_API_URL", "https://api.twilio.com")
    return Twilio::REST::Client.new(sid, token) if base_url == "https://api.twilio.com"

    Twilio::REST::Client.new(sid, token, nil, nil, ProxyHttpClient.new(base_url))
  end

  # Rewrites the Twilio API host so the gem can target MIM DevLab.
  class ProxyHttpClient < Twilio::HTTP::Client
    def initialize(base_url)
      super()
      uri         = URI.parse(base_url)
      @proxy_host = "#{uri.scheme}://#{uri.host}"
      @proxy_base = "#{uri.scheme}://#{uri.host}:#{uri.port}"
      @proxy_port = uri.port
    end

    def request(host, port, method, url, params = {}, data = {}, headers = {}, auth = nil, timeout = nil)
      rewritten_url = url.sub(%r{\Ahttps?://[^/]+}, @proxy_base)
      super(@proxy_host, @proxy_port, method, rewritten_url, params, data, headers, auth, timeout)
    end
  end
end
```

### Email delivery tracking

Set `custom_args: { notification_id: record.id.to_s }` in your `mail()` call. MIM DevLab flattens every custom arg onto each event in the lifecycle so your app can update the delivery status on the corresponding record. Add `mp_scenario` to drive a bounce, deferral, or open/click instead of a plain delivery.

```ruby
mail(
  to:          recipient,
  subject:     "Your subject",
  custom_args: { notification_id: @notification.id.to_s }
)
```

### Webhook controllers

**SMS** — validate with `Twilio::Security::RequestValidator`:

```ruby
require "twilio-ruby"

class SmsWebhookController < ApplicationController
  skip_before_action :verify_authenticity_token

  before_action :verify_twilio_signature

  # Called once per state change: queued, sent, then delivered — or failed /
  # undelivered with an ErrorCode.
  def update
    notification = Notification.find_by(sms_id: params[:MessageSid])
    notification&.update_columns(
      sms_delivery_status: params[:MessageStatus],
      sms_error_code:      params[:ErrorCode]
    )
    head :ok
  end

  private

  def verify_twilio_signature
    token     = ENV["TWILIO_AUTH_TOKEN"]
    validator = Twilio::Security::RequestValidator.new(token)
    unless validator.validate(request.original_url, request.POST, request.headers["X-Twilio-Signature"].to_s)
      head :forbidden
    end
  end
end
```

**Email** — validate with ECDSA using the `SENDGRID_WEBHOOK_PUBLIC_KEY`:

```ruby
class EmailWebhookController < ApplicationController
  skip_before_action :verify_authenticity_token

  before_action :verify_sendgrid_signature

  # Every event in the lifecycle arrives here — processed, delivered, bounce,
  # dropped, deferred, open, click — so record the status rather than matching
  # on a single event type.
  TERMINAL_EVENTS = %w[delivered bounce dropped spamreport].freeze

  def update
    (params["_json"] || []).each do |event|
      next unless TERMINAL_EVENTS.include?(event["event"])
      next if event["notification_id"].blank?

      Notification.find_by(id: event["notification_id"])
                  &.update_columns(email_delivery_status: event["event"])
    end
    head :ok
  end

  private

  def verify_sendgrid_signature
    public_key = OpenSSL::PKey.read(Base64.decode64(ENV["SENDGRID_WEBHOOK_PUBLIC_KEY"]))
    signature  = Base64.decode64(request.headers["X-Twilio-Email-Event-Webhook-Signature"].to_s)
    payload    = request.headers["X-Twilio-Email-Event-Webhook-Timestamp"].to_s + request.raw_post
    head :forbidden unless public_key.verify(OpenSSL::Digest::SHA256.new, signature, payload)
  rescue OpenSSL::PKey::PKeyError, ArgumentError
    head :forbidden
  end
end
```

## License

MIT — see [LICENSE](LICENSE).

Portions of this project are derived from [Mailpit](https://github.com/axllent/mailpit) by Ralph Slooten, also MIT licensed.
