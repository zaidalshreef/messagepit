# SMS smart encoding

The [Messages API](https://www.twilio.com/docs/messaging/api/message-resource) describes `SmartEncoded` as an instruction to substitute selected Unicode characters with similar GSM-7 characters. DevLab's explicit text-only option applies a pinned local map adapted from the MIT-licensed [message segment calculator](https://github.com/TwilioDevEd/message-segment-calculator/tree/fa86a7a76be1829b2409ac22b0f5c4c72b6f28d7); the source file and its license are retained in `internal/twilio/`. Unmapped characters remain unchanged. The transformed body is captured and returned locally, and the existing segment estimate uses it. This is a simulator choice; it does not establish what a real service returns or delivers.

Omitted or false preserves the original body. True is rejected when a media URL is supplied, when the transformed body is empty, or when either the submitted or transformed body exceeds 1,600 Unicode scalar values. Empty, invalid, repeated, differently cased field names and query/form duplicates remain rejected before capture. A successful explicit transformation is labeled with `X-MIM-DevLab-Simulation: true`. Service-level defaults are not inferred, and no carrier delivery or billing is simulated.

## Earlier boundary

Before this follow-up, the simulator rejected `SmartEncoded=true` rather than silently ignoring it. The following checks record that earlier behavior and are retained as historical evidence.

- **FAIL, then PASS:** Before the change, the focused Go check received HTTP 201 for `true` and malformed or ambiguous fields in standalone, open and local-account modes, leaving ten captures in each. After the change, `TestSmartEncodingRequest` passed in all three modes for rejection, unchanged omitted/false Unicode bodies and local segment estimates, service and media requests, authorization and environment isolation.
- **PASS:** `TestSmartEncodingRejectsBeforeCallback` checked an approved synthetic local receiver in all three modes: enabled requests created neither captures nor queued scoped callback work and produced no observed callback; a later disabled request produced the existing simulated status sequence. Existing retention validation checks also passed.
- **PASS:** `scripts/verify-twilio-body-limit-sdk.sh <SDK prefix> <Go module cache> <Go build cache>` ran the existing guarded, network-isolated Twilio Node SDK 6.3.0 fixture in standalone mode. Explicit `false` preserved the body through create and fetch; `true` produced the expected error and did not enter the captured list. The three-mode checks above are Go handler tests, not SDK runtime checks in all modes.

## Local transformation follow-up

- **FAIL, then PASS:** `TestSmartEncodedCapture` initially returned HTTP 400 in standalone, open and local-account modes. The same focused test passed after the transformation was added. It checks the captured and fetched text and local segment estimate, scheduled content, scoped access and body clearing.
- **PASS:** focused race-enabled tests cover explicit true/false, invalid and duplicate values, media requests, empty or expanded bodies, Arabic and emoji, scheduled captures, callback behavior, isolated environments, storage failure and retry. Related MMS, body-fidelity, scheduling and segment-timing checks passed.
- **PASS:** isolated Node SDK 6.3.0 clients created and fetched transformed text in standalone, open and local-account modes. The standalone fixture also rejected the media combination and exercised scheduling, cancellation and existing response fields. In local-account mode, a viewer could read but not create a capture, and a credential from another environment could not fetch it.
- **PASS — license packaging:** the upstream MIT notice is retained with the map. A scratch-only probe confirmed that the build-context filter includes the exact notice; the image and release-archive configurations reference it. The application image and release artifacts were not built or published for this check.

The pinned map is a local snapshot and can differ from later reference updates. Other SDKs, external delivery, service-level defaults, deployed applications, clustered storage and the full regression remain unverified. M4.1 is checked only for its documented local subset; broader client behavior remains open.
