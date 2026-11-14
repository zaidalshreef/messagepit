# Sender-less service segment timing

A new outgoing SMS created with a Messaging Service ID and no explicit sender returns `"num_segments": "0"`. Fetch and list responses keep `"0"` while its local scenario is `accepted` or `queued`, or ends in `failed` before a simulated send. After the scenario reaches `sent`, `delivered` or `undelivered`, the existing local estimate is returned. Direct sends and service sends with an explicit sender retain their previous immediate estimate. The [Message resource reference](https://www.twilio.com/docs/messaging/api/message-resource) describes an initial zero count for service messages while a sender is pending.

This is an observable response change for sender-less service captures: existing clients may previously have received an immediate estimate instead of `"0"`. Zero means the simulator has not made an estimate available; it does not establish delivery, non-delivery, billing or cost. The later value is only the existing local text estimate, and media still uses the existing `"1"` placeholder. The simulator does not select a sender: `from` remains empty even as the simulated status advances. No carrier send or actual delivery occurs.

Timing uses the existing configured callback delay and calculated message scenario, independently of callback delivery. With zero delay, create still returns `accepted` and `"0"`, while a subsequent fetch can immediately show a terminal simulated status and estimate. Changing that configuration can change the calculated response for older captures. Clearing a message body preserves its original segment estimate for later simulated states.

## Focused local evidence

- **FAIL, then PASS:** sender-less create, accepted/queued reads, accepted body update and a failed-before-send scenario initially returned segment estimates in standalone, open and local-account modes. The same tests now return `"0"`, then show the local estimate after simulated send. They also cover explicit senders, media, simulated undelivered status, zero delay, redaction, list consistency and cross-environment denial; the sender remains empty throughout the sender-less path.
- **PASS:** existing segment-estimation, simulated send-time, service sender, callback, body-update and date-filter tests passed. An isolated standalone rqlite 10.6.4 test confirmed sender-less create and accepted fetch before and after reconnect, followed by the zero-delay local estimate.
- **PASS:** official Node SDK `twilio@6.3.0` used a disposable, network-isolated standalone simulator to check sender-less create `"0"`, the subsequent zero-delay estimate and the explicit-sender estimate. Repeat via `scripts/verify-twilio-body-limit-sdk.sh <sdk-prefix> <go-module-cache> <go-build-cache>`; the existing fixture also checks body limits and unpriced responses.

Actual sender selection, carrier encoding, delivery, billing, deployed applications, other SDKs and full regression remain unverified or unsupported.
