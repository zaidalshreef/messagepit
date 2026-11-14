# SMS segment estimates

Date: 14 November 2026. Owner: messaging. Starting candidate: `2159efe`. The existing incoming-message estimator now also serves text-only outgoing create, fetch and list responses; it does not split or deliver messages. [Reference documentation](https://www.twilio.com/docs/glossary/what-sms-character-limit) describes the usual GSM-7 and Unicode single and concatenated limits. The estimate is calculated with constant auxiliary memory rather than retaining one entry per character.

- **FAIL, then PASS:** Focused SQLite tests in standalone, open and local-account modes showed that outgoing long GSM, GSM extension, Arabic and emoji bodies previously returned `1` segment. The same create, fetch and list cases now return the expected estimates; a single-segment message and a media capture retain `1`.
- **PASS:** Existing incoming estimator boundary cases, including extension characters and Unicode supplementary characters at segment boundaries, passed on the same source-mounted local Go runtime. No real SMS provider was contacted.

These are local estimates, not carrier or billing evidence. Media segmentation, national shift tables, carrier-specific rules, smart encoding, actual delivery, other clients and full regression remain unverified. At that candidate the simulator returned an estimate immediately for service-based sends. The later [sender-less service timing change](sms-service-segment-timing.md) reports zero until the simulated send. M4.2 remains open.
