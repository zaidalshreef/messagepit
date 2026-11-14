# Select a saved template version in client sends

14 November 2026. Starting candidate: `4f659a2`. Supported multipart sends can specify `t:version`; prebuilt MIME and SMTP messages can specify `X-Mailgun-Template-Version`. Each selects a retained positive decimal DevLab revision from the existing environment template. Omission uses the current template. This is a local subset of the [documented send option](https://documentation.mailgun.com/docs/inboxready/api-reference/optimize/mailgun/messages/post-v3--domain-name--messages): arbitrary provider version tags and provider template management remain unsupported.

Template and version must exist in the selected environment. Invalid, duplicate or unavailable versions fail before capture; a version without a template is invalid. The template-only MIME header is removed from stored messages. A personalized batch keeps one resolved template snapshot, and the existing scheduled queue stores rendered content. Retention can remove older revisions, and standalone mode has no project templates.

- **FAIL, then PASS:** multipart and MIME requests selecting revision 1 previously returned HTTP 400. Focused open and local-account checks now cover historical versus current content, invalid and missing revisions, duplicate fields, viewer denial and environment isolation.
- **PASS:** a personalized MIME batch and an SMTP API batch rendered their selected version for each recipient; mixed version selections within one batch were rejected and the version header was absent from stored MIME.
- **PASS:** a scoped SMTP client/session rejected an unavailable version with SMTP 550, then captured revision 1 on the same connection, including a multi-recipient request. The scheduled MIME check retained the selected rendered content after the template changed.

Checks used synthetic data and the existing source-mounted development container. No external provider, deployed application, browser verification or full regression was run for this follow-up.
