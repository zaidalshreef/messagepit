# Mail Send content validation

For the JSON Mail Send adapter, a request without an available local template must contain at least one content item. Omitted, null and empty `content`, including an attachment-only request, return a structured HTTP 400 before any email or scheduled work is created. This applies to normal, scheduled and validation-only requests. The existing content-item validation remains in place. A valid local template can still supply its own content. See the [Mail Send error reference](https://www.twilio.com/docs/sendgrid/api-reference/mail-send/errors); this is a bounded local compatibility rule and does not send email through a provider.

- **FAIL, then PASS:** An omitted-content request initially returned HTTP 202 in standalone, open and local-account modes. The same focused test now checks omitted, null, empty and attachment-only content for immediate, scheduled and validation-only requests; none creates a capture or scheduled entry. Wrong and viewer credentials remain unauthorized, and another environment remains empty.
- **PASS:** A synthetic storage trigger caused a valid request to fail without storing a message. Removing it allowed the same valid content to be captured. Existing local-template-only, validation-only, scheduling and message-creation checks also passed.
- **PASS:** SendGrid Node SDK 8.1.6, constrained to disposable network-isolated local listeners, rejects contentless immediate and scheduled requests in standalone, open and local-account workspaces. The same fixture confirms valid scheduled and immediate requests still work.

No schema or consumer application changes were needed. Other SDK versions, real provider behavior and deployed clients remain unverified.
