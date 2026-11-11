# Service-token lifecycle verification

Snapshot: 12 November 2026. Tests: `34494de` on `feature/platform-foundation`, using synthetic credentials and isolated local SQLite. The corresponding application code is unchanged since `2634e77`.

- **PASS:** Storage tests reject malformed, expired and revoked credentials, cross-environment revocation, administrator service roles and invalid lifetimes. Issued credentials are limited to one environment and a viewer or developer role.
- **PASS:** Local management and capture tests verify that service credentials cannot manage tokens or retention, read a different environment, or capture with a viewer role. A four-channel loopback socket smoke rejected new captures with revoked credentials.
- **PASS:** SMTP protocol tests reject subsequent writes after a credential is revoked or expired, including on an already-authenticated connection. An expired credential also fails new authentication.
- **PASS:** `TestExpiredServiceTokenStopsNewAndOpenWebSocketUse` uses a real local HTTP/WebSocket server and bearer credential. It receives an authorized event, moves the synthetic token expiry into the past, rejects a new API request and WebSocket handshake, and verifies the existing connection closes before delivering another event. Existing tests cover project-role and token revocation on open event streams.
- **PASS:** The full `go test -count=1 ./...` suite, `go vet ./...`, and focused race tests for the SMTP and WebSocket cases passed.

The expiry tests modify only their temporary SQLite fixtures; they do not wait for the minimum real token lifetime. A WebSocket rechecks authorization before sending an event and on its periodic ping, so an idle revoked connection may remain open until the next check. These results do not establish remote TLS/proxy behavior or actual mobile Web Push delivery.
