# Outgoing SMTP greeting cleanup

Date: 14 November 2026. Starting candidate: `915e543`. The [Go SMTP client](https://pkg.go.dev/net/smtp#Client.Close) exposes `Close` to release its connection. Standalone automatic relay and forwarding create their own outgoing SMTP clients; open and local-account workspaces retain their existing scoped egress rules.

- **FAIL, then PASS:** A synthetic loopback SMTP peer rejected both EHLO and HELO and kept its side open. Both outgoing client constructors returned an error but left their TCP connection open. The rerun observes EOF for relay and forwarding; a subsequent connection to the same peer completes EHLO, NOOP and QUIT.
- **PASS:** When a synthetic peer advertises STARTTLS and rejects the upgrade, both constructors return an error and close without sending further commands. These two socket checks also pass with the Go race detector. Existing focused tests for relay and forwarding selection, local-account authorization, open-workspace scope, and scheduled/personalized egress restrictions also pass.

The first failing and final greeting checks used `go test ./internal/smtpd -run '^TestSMTPOutgoingGreetingFailureClosesConnection$' -count=1`. All recipients and peers were synthetic and loopback-only; no message was delivered. This covers greeting and failed-STARTTLS cleanup, not successful TLS negotiation, authenticated remote services, clustered storage, deployed networks or full SMTP acceptance. M3.1 remains open for broader transport and relay behavior.
