# Scoped HTTP capture transport: local verification

Snapshot: 12 November 2026. This is a bounded transport drill, not complete deployment or listener acceptance. The initial application image was built from `bb8f5b25df484a6f9324dc9b537bc3cec66e4c04`; the same drill passed again on `97d7a5eef2e88f6ccd2fc4f89e28d64a95b7e3fe`. [Container evidence](container-smoke-97d7a5e.md) records the updated image identities. Synthetic credentials, messages, projects and certificates were used throughout.

The test starts one DevLab container on an internal-only Docker network with no published host ports, plus a client in another network namespace. The four HTTP ingest listeners are deliberately bound inside that network so the client can exercise a remote connection. Separate test TLS proxies share DevLab's network namespace and forward to the listeners over loopback. A second controller in that namespace creates and checks two projects. The proxy certificate is generated for the application container name and explicitly trusted by the synthetic client.

- **PASS — Direct plaintext:** SendGrid, Twilio, observed-client SMS and webhook capture each returned 401 for a valid scoped developer credential presented from the other container. The same requests with forged `Forwarded`, `X-Forwarded-For` and `X-Forwarded-Proto` headers also returned 401. Neither project received captures.
- **PASS — Certificate validation:** each proxy was rejected with an untrusted test certificate, and a trusted certificate was rejected when addressed by the wrong hostname. No records were captured in these cases.
- **PASS — Verified TLS and scope:** each request through its verified HTTPS proxy succeeded and the assigned environment contained one email, two SMS records and one webhook. The other project remained empty.
- **PASS — Revocation and cleanup:** after the developer token was revoked, all four HTTPS requests returned 401 and the record counts remained unchanged. Synthetic captures, containers, network and temporary files were removed. Selected synthetic credentials, addresses and content were absent from verbose application logs.

Run with locally available DevLab and tools images:

```sh
python3 scripts/verify-shared-transports.py --image <local-devlab-image>
```

The tools image defaults to `golang:1.25.14` and must contain Go and Python 3. The proxy is a test fixture, not a production proxy configuration. The listeners themselves serve HTTP, and the tested proxy is trusted because it connects over loopback; deployment must control that namespace and correctly terminate and verify TLS for remote clients. The later [session transport drill](session-transport-verification.md) adds a bounded UI/API replay and proxy test. Real deployment certificate chains and proxy policy, native remote UI TLS, POP3, Prometheus, outbound paths and production topology remain unverified. SMTP has separate [TLS evidence](smtp-transport-verification.md). Those gaps and broader configuration cases remain open under M1.9.
