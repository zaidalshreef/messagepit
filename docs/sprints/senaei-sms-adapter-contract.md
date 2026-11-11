# Observed Senaei SMS client contract and simulator design

Status: implementation in progress. The observed contract comes from `app/Services/Sms/SmsService.php` at local `mim/qa` commit `c7e3d6cd3741bc7cd7325f23b5f33154d0dea8d5` and cached remote ref `242cd53a4acc1e868a9937ab27bb636249c6e118`; that source file has the same blob `46fd1d3ae80981b15a28a2570ab2dc8750d29206` on both. Neither ref is asserted to be the current remote, and the real application checkout is read-only.

The client posts a JSON object containing `src`, `dests` (an array), `body`, and integer `priority` to its configured `SMS_BASE_URL`, with a bearer token from `SMS_TOKEN`. It treats any HTTP 2xx response as success and retries failed attempts according to runtime configuration. This observation does not establish the complete OurSMS provider contract or other application callers.

The planned DevLab endpoint is `POST /msgs/sms` on the SMS adapter listener, conventionally port `8201`. It is available only in local-account shared mode and requires an environment-scoped developer service token. Remote credentials require TLS or a trusted local TLS-terminating proxy; forwarded headers alone are not trusted. The token selects the environment, regardless of any client-provided environment claim.

The adapter accepts JSON `src`, `dests`, `body`, and optional integer `priority`; it records one scoped SMS per destination as one atomic batch. Priority is accepted for this client but has no simulated delivery effect. It returns HTTP 202 and a simulator-specific accepted count when the full batch is captured. Invalid, unauthorized, oversized or failed requests return non-2xx responses without a partial batch. It never forwards an SMS or sends delivery callbacks.

The initial limits are 1 MiB for the complete JSON request, 100 destinations, and 128 UTF-8 bytes for each source and destination. Repeated accepted requests create additional captures; the observed client supplies no stable idempotency key, so an ambiguous network failure followed by a retry can produce duplicates. These are explicit simulator constraints, not claims about OurSMS behavior.

Acceptance requires synthetic client tests, malformed and oversized requests, revoked/viewer credentials, cross-environment isolation, failure and retry, and cleanup. The actual Senaei deployment and the current remote branch remain unverified until separately tested through runtime configuration.
