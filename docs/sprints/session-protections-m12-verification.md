# Session and browser protections: focused verification

Date: 15 November 2026. The application runtime source was `05cf8c4b`; the
follow-up adds handler tests and documentation without changing session logic.
All credentials, certificates, accounts and data were synthetic.

- **PASS — session handler suite:** `go test -race -count=1 ./internal/websession`
  passed with Go 1.25.14. The suite covers session expiration, sign-out,
  same-origin and cross-origin requests, cookie attributes, permitted local and
  remote HTTP configurations, TLS and the existing proxy limit checks. The new
  tests also cover separate IPv4/IPv6 peers, shared limits despite changes to
  username, source port or forwarded address, recovery after refill, and the
  concurrent password-check limit and its recovery.
- **PASS — password-change invalidation:** on integration source `2d6cd9ba`,
  `go test -count=1 -run '^TestLocalSignInAndProjectIsolation$' ./server`
  exercised a real SQLite-backed local-account session. Changing the user's
  password invalidated the existing session and old credentials, while the new
  credentials worked. An administrator reset also invalidated the session; the
  reset credentials worked until the user was disabled.
- **PASS — certificate chain and origin:** a source-mounted local-account app
  accepted an HTTPS request through a TLS proxy connected over loopback. A
  client that explicitly trusted a synthetic root validated the leaf and
  intermediate chain and signed in. The client rejected an untrusted chain and
  wrong hostname. With a valid session, a cross-origin group mutation returned
  403. Certificate and hostname verification were enabled for these checks.
- **FAIL, then PASS — certificate fixture:** the first synthetic leaf omitted
  its authority key identifier, so the strict client rejected the chain before
  readiness. The same check passed after correcting that fixture extension;
  verification was not disabled.
- **FAIL, then PASS — browser fixture:** the first browser invocation could not
  launch because the bundled Playwright headless binary was absent. The rerun
  used the installed Chrome executable in an isolated headless session. The
  normal browser rejected the untrusted synthetic certificate. A second session
  used a test-only public-key pin and successfully signed in through the proxy,
  checked the Secure, HttpOnly and Strict SameSite cookie, signed out and
  rejected replay of the old cookie. The pin is an exception for this test
  certificate, not a deployed trust chain. No screenshots were created.

The [operations guide](session-proxy-operations.md) records the deliberate
direct-peer rate-limit decision, its effect on users behind a proxy or NAT, and
certificate configuration and rotation. The limiter and sessions remain
per-process. This verification used local containers and synthetic
certificates; it does not establish a real deployed certificate, proxy policy,
multi-instance session behavior, physical device, or release-wide security
acceptance. Deployment and listener topology remain under M1.9. The temporary
test containers, keys and databases were removed; existing preview instances
were left running.
