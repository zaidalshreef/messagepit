# SMS response when no sender is selected

The provider-shaped SMS create, fetch, list and body-update responses now include `"from": null` when the captured sender is empty. A supplied sender remains a string, including for incoming captures. The [Messaging Service example](https://www.twilio.com/docs/messaging/services) shows a null sender when a service message has no selected `From` value.

This is an observable response change: clients previously received an empty string and must now handle JSON null for an absent sender. The simulator still stores the existing empty sender and does not choose a sender, contact a carrier or change the generic inbox representation. Existing callback form fields remain unchanged, including an empty `From` field for a sender-less service capture. Simulated status and segment timing retain their existing behavior; a later simulated status is not evidence of sender selection or delivery. This response mapping also applies to older captures whose stored sender is empty.

## Focused local evidence

- **FAIL, then PASS:** standalone, open and local-account create, fetch, list and body-update responses originally returned `"from": ""` for a sender-less message. The same checks now return an explicit null, including after simulated status progression. Explicit and incoming sender values remain strings; stored content, scope denial and generic corrupt-read recovery remain unchanged.
- **PASS:** existing service capture, segment timing, fetch authorization and the signed callback test passed; the callback still contains the existing empty `From` form value. The official Node SDK `twilio@6.3.0` exercised null and explicit senders through create, fetch, list and update in a disposable network-isolated standalone simulator. Repeat via `scripts/verify-twilio-body-limit-sdk.sh <sdk-prefix> <go-module-cache> <go-build-cache>`; the fixture also checks body limits, pricing and simulated segment timing.
- **PASS:** an isolated standalone rqlite 10.6.4 test checked the null sender on create and fetch, after reconnect and after simulated progression, alongside the existing segment behavior.

Sender-pool selection, live-provider behavior, carrier delivery, deployed applications, other SDKs and full regression remain unverified or unsupported.
