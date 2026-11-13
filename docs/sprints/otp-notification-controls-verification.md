# OTP notification controls: local verification

Date: 13 November 2026. This covers the controls used to enable or disable background OTP notifications. It does not establish actual mobile or push-provider delivery; see the earlier [local push evidence](otp-push-verification.md).

## Findings and reruns

- **FAIL, then PASS:** A subscribed session on a browser without push support had no disable button. The control now permits a server-side disable and explains when device cleanup cannot be verified.
- **FAIL, then PASS:** A simulated device unsubscribe failure prevented any server disable request. Device cleanup steps and the server request are now attempted independently; the UI reports incomplete device cleanup. If the server request fails, it retains the enabled state and offers a retry instead of reporting success.
- **FAIL, then PASS:** A failed status request appeared as off, and an operation completed after an environment switch displayed its result in the wrong environment. The control now reports unavailable status, provides a retry, and refreshes the current environment after an older operation finishes.
- **FAIL, then PASS:** A second tab could disable the server subscription while the first still displayed it as on. Selected same-origin tabs now exchange an invalidation message and recheck status; focus/visibility also refreshes status when cross-tab messaging is unavailable. Peer updates are deferred while an operation is pending.
- **PASS:** The control, status and selected errors are available in English and Arabic. Simulated permission denial remained actionable after switching language; a 320-pixel Arabic/RTL dark view had no document overflow. A contrast measurement taken during the theme transition initially failed; after the transition settled, the tested action met 4.5:1. This is not a full accessibility audit or native-language review.

## Scope of verification

Disposable open and local-account workspaces ran the same Chromium scenarios using mocked browser permission, service worker and push-subscription operations. The failure cases covered unsupported browser APIs, failed unsubscribe, failed server disable and retry, failed status load and retry, environment change during disable, deferred peer refresh, and focus refresh without `BroadcastChannel`.

A separate pair of source-mounted workspaces used the real local notification API and synthetic VAPID keys. Browser device APIs remained simulated. Both modes enabled one environment, replaced it with another, disabled it, and verified server state; they also disabled from a second tab without browser push support and observed the first tab update. Focus and visibility events in the first tab were suppressed for that cross-tab check. No captured OTP was sent to a push provider during the drill.

Focused Go race tests cover open-device isolation, local-account scope and revocation, and manager disable/session behavior. The full local Go suite, frontend build and lint passed. At this checkpoint, a real service worker and simultaneous tab operations were not tested; the subsequent [overlap follow-up](otp-notification-overlap-verification.md) records additional checks and remaining limits. Physical iOS/Android browsers, operating-system permission flow, and live Apple, Google or Mozilla push delivery remain unverified. The controls are translated, but the system notification text is still English. Subscriptions remain in memory and queued alerts may arrive briefly after new sends stop.
