# Base64 webhook signature checks

The existing scoped signature check also accepts a standard, padded Base64 encoding of the HMAC-SHA256 digest. This is an encoding choice for the same raw-body calculation, not a separate provider integration. An omitted `encoding` keeps the existing hexadecimal behavior; `base64` requires the standard alphabet, correct padding and zero padding bits. Invalid signature text reports `mismatch`; invalid request encodings return 400. The optional prefix remains literal.

[Shopify's webhook documentation](https://shopify.dev/docs/api/events/latest) describes a Base64 HMAC-SHA256 signature over raw body bytes. The generic check supports that core calculation; it does not model delivery IDs, timestamps, origin verification, key rotation, replay prevention or complete provider behavior. It makes no outbound request. The test secret remains transient and is cleared from the form on submit, encoding change or capture change.

- **Initial failure:** the focused Base64 tests could not compile before the encoding field was implemented.
- **PASS:** race-enabled QA checks use the published HMAC vector and cover hexadecimal compatibility, a literal prefix, wrong key and body, missing and repeated headers, unpadded and URL-safe text, nonzero padding bits, malformed fields and duplicate request keys.
- **PASS:** scoped API checks use binary captured bytes and cover match, mismatch, invalid and restricted headers, cross-project denial, a corrupted capture followed by repair, user revocation and in-flight service-token revocation. Synthetic secrets and signature values are absent from responses.
- **PASS:** the actual scoped route checks both the existing hexadecimal request and a Base64 request, including denial for an ungranted user. The OpenAPI YAML and served JSON agree.
- **PASS:** the UI build and targeted lint and formatting checks passed. The first formatting check failed; the formatted rerun passed.

Checks used the existing development container and disposable SQLite test databases. No browser, physical-device, broad load or full-suite test was performed for this extension. These checks do not close M4.3.

The focused Go commands were:

```sh
go test -race ./internal/qa -run 'Test(WebhookHMACBase64|ParseWebhookHMACEncoding|WebhookHMACSHA256Check|ParseWebhookHMACRequest)$' -count=1
go test -race ./server/apiv1 -run 'TestWebhookHMAC(Base64ScopeAndRecovery|AssertionScopeAndRecovery|AssertionRechecksRevokedService)$' -count=1
go test -race ./server -run '^(TestScopedWebhookHMACRoute|TestScopedOpenAPIRegenerationInput)$' -count=1
```
