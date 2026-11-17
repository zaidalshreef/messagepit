# Provider compatibility roadmap

Updated 15 November 2026. Provider interoperability is an active priority within the broader MIM DevLab developer platform. Use the [Mailgun](mailgun-parity-plan.md) and [Postmark](postmark-simulator-plan.md) references to identify useful shared workflows and implement local compatibility where applications need it. Complete one workflow and its verification before starting another. An inventory row is a research or test target, not a claim of support or a mandate to duplicate provider-specific products. Use synthetic, local clients and isolated workspaces; record each SDK version, endpoint, supported fields, response and failure behavior. Keep application repositories unchanged and configure them at runtime for future integration drills.

[Scoped simulated email events](scoped-email-event-workflow.md) now use one approved-destination workflow for selected SMTP and email API captures, with optional signing, recipient isolation, retries and restart recovery. They do not establish full webhook compatibility for every provider.

[Single-object simulated email events](single-object-email-events.md) extend that same workflow with an unsigned delivery or hard-bounce object for compatible receivers. Their values are synthetic; no delivery, bounce lookup or recipient suppression is implied.

Developers can also [queue a selected email event scenario](../../README.md#email-event-webhooks) for an existing capture and approved receiver. Focused local checks cover signed ordered events, stable retry IDs, isolated access, revoked credentials at submission, withdrawn approval, queue rollback, oversized event data and recovery after closing and reopening the database. Frontend lint and build pass; browser interaction, process-kill recovery, the full regression and broader event formats remain unverified.

[Simulated incoming SMS](simulated-inbound-sms-workflow.md) adds a separately approved receiver, selected signed form fields, failure/delay cases and restart recovery to the existing shared inbox. It does not send carrier messages or establish full SMS-provider compatibility.

[Simulated incoming email](simulated-inbound-email-workflow.md) sends a selected capture's parsed contents and attachments to a separately approved test receiver using the existing inbox and callback queue. It does not receive real email or establish full provider compatibility.

[Array loops in email templates](template-array-loop-workflow.md) reuse the shared renderer for selected application-client formats. Focused local checks passed; broader template syntax and the full regression run remain open.

[MIME template headers](mime-template-workflow.md) connect prebuilt messages and SMTP to those same environment templates, including recipient-variable and SMTP API batches and scheduled captures.

[Template version selection](template-version-send-workflow.md) lets supported multipart and SMTP/MIME sends use a retained numeric revision from the same local template history. Arbitrary provider version tags remain unsupported.

[Scoped template client reads](template-client-read-prerequisites.md) use persistent local numeric identities and the existing shared templates for bounded list, detail and send operations. [Shared layouts](email-template-layout-workflow.md) extend those paths; cross-page snapshots and broader template API coverage remain open.

[Scoped template client updates and deletions](client-template-lifecycle-verification.md) reuse that store and its revision, authorization and layout-use rules. Unchanged retries avoid duplicate revisions when their layout snapshot is also unchanged. The client contract remains a local subset.

[Template draft copies](email-template-duplicate-workflow.md) let writers reuse editor content or layouts in the same environment through the existing template store; they do not copy provider accounts or add another template store.

[Stored-email discovery and retrieval](stored-email-retrieval-workflow.md) use capture-bound keys, source domains and actual envelope recipients from the existing inbox. [Local copying](stored-email-recapture-workflow.md) reuses a capture's MIME with a separate recipient envelope, without external delivery. The event, detail and copy endpoints are a bounded local subset; other event types and full provider pagination remain open.

[Compressed email requests](compressed-email-request-verification.md) use the existing capture, scheduling and validation paths with separate wire and decoded size limits.

[Validation-only email requests](email-validation-only-verification.md#shared-email-api-follow-up) share one option across the supported email API formats without creating inbox, scheduled or callback records. An existing client test token also selects this behavior where workspace authentication permits it.

[Requested tracking settings](multipart-tracking-verification.md) from multipart clients, [JSON clients](json-email-tracking-verification.md), and [MIME headers](mime-header-tracking-verification.md) use shared capture metadata and the same detail view. They do not introduce tracking resources or establish real engagement.

[Requested delivery settings](email-delivery-security-verification.md) preserve selected TLS, certificate-verification and signing requests from multipart, MIME and SMTP clients. The local capture does not perform or prove those operations; configured relay paths reject requests they cannot guarantee.

[Email address format checks](../../README.md#check-email-address-formats) offer local batch syntax checks in the workspace and API without contacting domains. Focused local Go checks cover standalone, open and scoped access, malformed input, 100-address batches, isolation and token revocation; frontend lint and build pass. Browser interaction and the full regression remain unverified. The check does not establish mailbox existence or deliverability.

[Unicode length checks](postmark-capture-verification.md#unicode-length-follow-up) align the selected single, batch and template email paths with the documented sender and subject limits, while preserving the existing local template-rendering bounds.

[Email size checks](json-email-size-limits-verification.md) apply bounded local body and encoded-message limits to selected single and batch JSON requests. Exact external-provider accounting remains unverified.

[Test-mode option checks](mailgun-capture-verification.md#test-mode-option-follow-up) cover both supported multipart formats through the same local capture and scheduling paths.

[SMTP test-mode checks](smtp-test-mode-verification.md) ensure an explicit test-only header suppresses automatic standalone relay and forwarding while preserving local capture.

[Text and HTML footer checks](email-footer-verification.md) cover a bounded JSON sending option through the existing inbox and scheduled queue, including selected SDK and template cases.

[Explicit blind-copy settings](json-email-blind-copy-verification.md) use the existing recipient metadata and simulated callback path for the first JSON-email personalization.

[Captured email read checks](postmark-capture-verification.md#captured-message-read-follow-up) use the returned message ID to retrieve local message detail or raw MIME; [search checks](postmark-capture-verification.md#captured-message-search-follow-up) add scoped pagination and filters over the same inbox.

[Capture-time checks](email-search-time-bounds.md) align new message details and date search; historical records without a reliable capture time remain explicitly unknown.

[Message-tag header metadata](email-message-tag-metadata-workflow.md) adds bounded key/value header capture and search to SMTP and prebuilt MIME, including personalized and scheduled messages.

[SMS deletion checks](twilio-delete-verification.md) let application clients remove their own captured messages through the existing inbox and ownership rules. [SMS body update checks](sms-redaction-verification.md) cover clearing the body while retaining the record.

[SMS media reference deletion](sms-media-delete-workflow.md) lets clients remove an individual local reference without changing the IDs of the remaining ones. It does not fetch or delete the external file.

[SMS recipient-action feedback](sms-feedback-workflow.md) uses the same scoped capture and detail to record an application's explicit confirmation. It is a local report, not evidence of carrier delivery or a person's action.

[SMS body-limit checks](twilio-body-limit-verification.md) validate a bounded Unicode approximation before capture or callback creation.

[SMS retention-option checks](twilio-retention-validation.md) reject discard and obfuscation requests that the local capture cannot honor.

[SMS queue validity](sms-validity-queue-workflow.md) now simulates a durable local hold, expiry and handoff, with consistent inbox, client fetch/list and automatic callback outcomes. Environment administrators can set a local default for unchanged clients; an explicit valid period takes precedence. The [earlier rejection checks](sms-validity-period-verification.md) retain the historical gap. JSON and multipart request bodies are rejected rather than silently ignored; broader provider parity, other SDKs, clustered behavior and real carrier delivery remain open.

[SMS smart-encoding checks](sms-smart-encoding-verification.md) support an explicit text-only local character-substitution request using a pinned map and the existing inbox and segment estimate. Media combinations and service-level defaults remain unsupported.

[Forced-MMS simulation](sms-forced-mms-workflow.md) supports an explicit local text-only mode through the existing capture and callback workflow. The [earlier rejection checks](sms-force-mms-verification.md) describe the prior implementation; real carrier conversion and delivery remain outside the simulation.

[Manual SMS status simulations](simulated-sms-status-workflow.md) reuse the approved status receiver and durable queue for existing outgoing captures, with bounded activity history.

[Local SMS scheduling](sms-scheduling-assessment.md) supports a bounded durable simulation, cancellation and recovery using the existing scoped callback policy. It does not send through a carrier or establish complete provider parity.

1. **SendGrid:** finish the documented Mail Send subset, including per-personalization overrides, attachments, recipient and batch semantics. [Personalized content checks](sendgrid-substitutions-verification.md) cover bounded personalization-level substitutions. A [reusable local template workflow](email-template-workflow.md) supports a limited dynamic-template subset, and [JSON scheduling](json-email-scheduling.md) supports bounded request and personalization times. Broader template syntax and lifecycle, provider batch management and other unsupported fields remain open. Root-level substitutions remain rejected; the current [personalization reference](https://www.twilio.com/docs/sendgrid/for-developers/sending-email/personalizations) documents substitutions in personalizations but does not list them among the message-level overrides, so do not claim that contract without further evidence. Test official SDKs, error responses, local-account and open-workspace isolation, standalone storage failures and callback behavior. [Attachment evidence](sendgrid-attachment-verification.md), [subject evidence](sendgrid-subject-verification.md), [sender evidence](sendgrid-from-verification.md), [reply-address evidence](sendgrid-reply-to-verification.md), [personalized-header evidence](sendgrid-personalized-headers-verification.md), [blind-recipient evidence](sendgrid-bcc-verification.md), [category tag checks](sendgrid-category-tags-verification.md), [scoped batch evidence](sendgrid-batch-atomicity-verification.md) and [standalone failure evidence](sendgrid-storage-failure-verification.md) cover selected cases only. See the [official Mail Send reference](https://www.twilio.com/docs/sendgrid/api-reference/mail-send/mail-send).
2. **SMTP and Twilio:** extend protocol and client coverage around real application settings. [SMTP requested-tracking checks](smtp-tracking-verification.md) record supported headers in the existing email detail without adding tracking resources. [SMTP category checks](smtp-category-tags-verification.md) and [repeated-tag checks](smtp-repeated-tags-verification.md) and [MIME header-tag checks](mime-header-tags-verification.md) cover shared tags and selected standalone event shapes; [SMTP scheduling checks](smtp-scheduled-capture.md), [recipient-specific scheduling](smtp-api-recipient-scheduling.md), [SMTP substitutions](smtp-substitutions-workflow.md), [SMTP event metadata](smtp-event-metadata-workflow.md) and [recipient-variable headers](smtp-recipient-variables-workflow.md) cover bounded formats through the existing inbox and queue. [Media capture evidence](twilio-media-verification.md), [Messaging Service checks](twilio-messaging-service-verification.md), [message-fetch checks](twilio-fetch-verification.md) and [paged list checks](twilio-list-verification.md) cover bounded subsets of Twilio's [Messages API](https://www.twilio.com/docs/messaging/api/message-resource); sender-pool selection, media retrieval, provider-side validation and other operations remain open. Exercise transport, invalid inputs, message ownership and callback failures.
3. **Senaei and observed SMS gateways:** validate the existing OurSMS-shaped adapter against unchanged applications using runtime-only configuration. The separate [MIM-client subset](mim-sms-client-verification.md) supports the selected applications' JSON and API-key shape, with local client and isolation evidence. Add other gateway contracts only after inspecting actual request/response shapes and credentials; test callbacks and retries with local receivers. The [application integration review](external-app-integrations.md) is not deployed-runtime acceptance.
4. **Mailgun and other email APIs:** the [selected Mailgun multipart capture](mailgun-capture-verification.md), [variable checks](mailgun-variable-verification.md), [shared-template checks](multipart-template-workflow.md), [recipient-variable workflow](recipient-variables-workflow.md), [prebuilt MIME batches](mime-recipient-variables-workflow.md), [variable containers](mime-variable-container-workflow.md) and [header metadata](message-header-metadata-workflow.md) support bounded client workflows; the full Send, Validate, Inspect and Optimize inventory remains open. [Postmark single and batch capture](postmark-capture-verification.md), [bounded template sends](template-reference-workflow.md), [shared application metadata](message-metadata-workflow.md) and [SMTP metadata capture](smtp-application-metadata-verification.md) support selected local clients. Its broader [reference review](postmark-simulator-plan.md) covers SMTP, streams, inbound, templates, bulk, callbacks, reporting and Rebound. Assess [Amazon SES](https://docs.aws.amazon.com/ses/latest/dg/attachments.html) against local application demand. Their HTTP/MIME, authentication, response and attachment contracts differ, so an SMTP capture does not by itself prove their HTTP API compatibility.
5. **AI providers:** preserve administrator-approved OpenAI-compatible endpoints, model selection and the security of existing enabled functionality. Additional workflows, provider expansion and real-model evaluation are deferred to a later release. The supplied MIM model hostname returned NXDOMAIN from the local DNS resolver on 14 November 2026; availability from other networks was not established.

For every selected provider, define the supported operations and fields, explicitly document unsupported or simulated behavior, and test success, validation, credentials, scope, limits, failure and retry behavior using actual client libraries where available. Additional providers remain open; this inventory is not exhaustive.
