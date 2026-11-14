# SMS API unavailable pricing

The local SMS simulator has no carrier billing or currency data. Its message create, fetch, list and body-update responses now include `"price": null` and `"price_unit": null`, regardless of simulated message status, media, direction or sender selection. Both keys remain present. The [Message resource reference](https://www.twilio.com/docs/messaging/api/message-resource) describes price as an amount billed and shows a null price when unavailable; a [Messaging Service example](https://www.twilio.com/docs/messaging/services) also shows a null currency. No external billing was checked.

This is an observable compatibility change: responses previously returned the strings `"0"` and `"USD"`. Clients must treat both fields as nullable rather than parse `"0"` as an actual charge. Existing captures need no migration; other message fields, segment estimates, status simulations, authorization and callback behavior are unchanged. Null means pricing is unavailable and is not a real billing result.

## Focused local evidence

- **FAIL, then PASS:** SQLite checks initially found the old placeholder strings in create, fetch, list and update responses in standalone, open and local-account modes. The same checks now confirm both explicit JSON nulls for ordinary, failed, media, service-based and incoming synthetic captures. Another environment could not fetch a scoped capture; a corrupt record produced a generic error and recovered after repair.
- **PASS:** existing scoped fetch, list, body-update, simulated status and feedback checks passed. An isolated standalone rqlite 10.6.4 fixture confirmed unpriced create and paged list results, with the list checked again after reconnecting.
- **PASS:** the official Node SDK `twilio@6.3.0` exercised create, fetch, list and update against a disposable, network-isolated standalone simulator and received null for both fields. Repeat using `scripts/verify-twilio-body-limit-sdk.sh <sdk-prefix> <go-module-cache> <go-build-cache>`; that existing fixture also checks message-body limits. No image was rebuilt.

Live-provider billing, deployed applications, other SDKs, browser behavior and full regression were not tested.
