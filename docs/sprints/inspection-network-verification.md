# Inspection network policy: local verification

Snapshot: 12 November 2026. Application commits `0164e37` and `a7670f8` extend the shared address check; `c3870ce` makes bracketed IPv6 links visible to link inspection. This is selected-range evidence, not a complete inventory of every special-purpose network or a substitute for deployment egress controls.

The default inspection dialer resolves a host, checks every result and dials a checked address. In addition to the existing loopback, private, link-local, unspecified and multicast checks, it now rejects `0.0.0.0/8`, `100.64.0.0/10`, `198.18.0.0/15`, `240.0.0.0/4` and `64:ff9b:1::/48`. It also checks IPv4 addresses embedded in the well-known `64:ff9b::/96` NAT64 prefix against the same policy. Invalid IP values fail closed. [IANA's IPv4 registry](https://www.iana.org/assignments/iana-ipv4-special-registry) identifies shared and benchmarking ranges as non-global; its [IPv6 registry](https://www.iana.org/assignments/iana-ipv6-special-registry) identifies the local-use NAT64 prefix. Go's [`IP.IsPrivate`](https://pkg.go.dev/net#IP.IsPrivate) covers RFC 1918 and IPv6 unique-local space but does not cover RFC 6598 shared space.

- **Initial FAIL:** focused tests showed that shared IPv4, IPv4-mapped shared addresses, and private/shared addresses represented by well-known NAT64 were not rejected. A canceled context and a Docker network without connectivity ensured no test could contact those destinations.
- **Second FAIL:** additional tests found that selected `0/8`, benchmarking, reserved IPv4 and local-use NAT64 addresses were also permitted. The same tests passed after the selected prefixes were added. Adjacent public addresses and a public IPv4 address represented by the well-known NAT64 prefix remained allowed by this policy.
- **Application drill FAIL and rerun:** on the earlier `97d7a5e` image, an isolated link check did not report the selected IPv4 links as blocked. On `a7670f8`, those IPv4 links were blocked, but bracketed IPv6 links were omitted by the parser. On the clean `c3870ce` image, the same synthetic email produced blocked results for all five selected IPv4/NAT64 links; a public test address was distinguished from the block policy but remained unreachable because the container had no network. The synthetic capture and token were removed.
- **PASS:** the full Go suite and vet passed on `c3870ce`. Focused race checks covered the address classifier, dialer and link checker; earlier focused tests also covered HTML inspection, Web Push and the screenshot proxy using their existing fixtures.

Repeat the offline application drill with locally available DevLab and tools images:

```sh
python3 scripts/verify-inspection-policy.py --image <local-devlab-image>
```

The application container uses `--network none`, and the synthetic client shares only its loopback namespace. The operator's explicit `--allow-internal-http-requests` option continues to override the inspection restriction; the focused canceled-dial test verifies the policy decision, not actual access to a private service. Web Push uses the same dialer without that override and also limits provider hostnames; actual push-service delivery was not tested here.

**Open — security/platform owner:** compare the remaining IANA special-purpose prefixes, globally reachable exceptions, transition mechanisms and organization-specific routing against deployment requirements; add focused tests and an explicit policy where needed. The current list is not exhaustive, and DNS or routes can make otherwise public-looking addresses internal. Enforce deployment-level egress restrictions as well. Other HTML, text and URL forms, redirect chains and real DNS rebinding remain separate verification work.
