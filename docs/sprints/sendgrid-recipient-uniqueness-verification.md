# JSON email recipient uniqueness

Within one personalization, DevLab rejects a repeated recipient across To, Cc and Bcc before creating any capture or scheduled work. The [Mail Send error reference](https://www.twilio.com/docs/sendgrid/api-reference/mail-send/errors) describes recipients as unique within a personalization block. DevLab compares parsed addresses without case, consistent with its existing callback-recipient handling; this is a local comparison rule. Different personalizations remain separate local work, even if they use the same address. No external email is sent.

- **FAIL, then PASS:** Duplicate Cc/Bcc or repeated Bcc entries initially returned HTTP 202 in standalone, open and local-account modes. The rerun covers every To/Cc/Bcc collision, case variants and display-name forms in a later personalization, with immediate, scheduled and validation-only requests. Invalid requests return a structured 400 without echoing the address, storing a capture or scheduling work.
- **PASS:** Invalid and viewer credentials remain unauthorized; a second environment remains empty. A synthetic storage failure leaves the inbox empty, and a corrected request with two distinct personalizations succeeds after the failure is removed.
- **PASS:** SendGrid Node SDK 8.1.6, restricted to disposable network-isolated standalone, open and local-account listeners, receives 400 for duplicate To/Cc addresses in immediate and scheduled requests. Existing valid scheduled and immediate client workflows passed in the same runs.

The check does not merge or silently remove duplicate addresses, and it does not establish provider behavior across different personalization objects, other SDK versions or deployed applications.
