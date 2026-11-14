# MIM DevLab runtime surface inventory

Snapshot: 12 November 2026. Initial source candidate inspected: `ead2ba815b7f511d95cca2a21aebb45264813a5f`; the observed-client SMS listener was added at `bb8f5b2` and is recorded below. This is a source inventory with planned owners and checks, not proof that every security, compatibility or deployment gate passes. The comprehensive plan and task tracker remain authoritative for acceptance status. Paths below are repository-relative; `/` in route names represents the configured `MP_WEBROOT`.

## Operating modes and trust boundaries

- **Standalone:** local accounts and project-scoped access are not enabled. UI/API basic authentication, SMTP password authentication, provider keys and POP3 authentication depend on configuration. Unconfigured authentication can leave supported standalone paths open; select bindings and credentials deliberately.
- **Shared local accounts:** `MP_LOCAL_AUTH` enables local username/password sessions; no SSO. The server wraps the UI/API router in `internal/websession`; local account state is rechecked. System administrators can use legacy instance-wide paths; non-admins are limited to allowed shared paths. Project membership is an explicit grant separate from group membership. A service token has one environment, role and expiry. Handler-level checks still require a route-by-route audit.
- **Authorization roles:** the `internal/access` policy allows viewer read, developer read/write and project admin read/write/manage; unknown roles and operations are denied. Group administration, system administration, local user management and service credentials have additional boundaries. M1.3 owns the complete operation matrix; the role table alone does not prove all handlers enforce it.
- **Storage:** an empty database path creates a temporary SQLite file; a local path uses SQLite, with WAL unless disabled. Standalone may use the rqlite driver. Shared mode rejects rqlite because its transactional requirements are not met. In-memory browser sessions, WebSocket subscriptions and OTP push registrations are lost on process restart; do not infer multi-instance support.

## Inbound listeners

| Listener and source | Declared default / mode | Boundary to verify | Owner and planned verification |
| --- | --- | --- | --- |
| UI/API/WebSocket, `server.Listen` | `[::]:8025`; configured TCP or Unix socket; optional TLS | Standalone optional UI auth; shared local session, same-origin checks, restricted member paths and selected service-token paths; public health and exact PWA assets are exceptions. Requests carrying a local session cookie require direct TLS or a loopback peer. | Platform/identity: M0.6, M1.1–M1.9, M6.10; [session transport evidence](session-transport-verification.md) covers a bounded proxy case; deployment and native remote UI TLS remain open. |
| SMTP, `internal/smtpd.Listen` | `[::]:1025`; TCP or Unix socket; optional STARTTLS/implicit TLS | Shared mode requires an environment-scoped developer credential; insecure SMTP auth is an explicit local-testing option. | Messaging/security: M1.5, M1.7, M1.9, M3.1; real clients, TLS/auth, ownership, revocation and limits. |
| SendGrid capture, `server.ListenSendGrid` | `127.0.0.1:8100`; `POST /v3/mail/send`; disabled when bind is empty | Shared mode requires a scoped bearer credential over TLS or direct loopback; standalone may use its configured key. The dedicated listener itself serves HTTP. | Messaging: M1.5, M1.9, M3.3; official SDK and negative/size tests. |
| Twilio SMS capture, `server.ListenTwilio` | `[::]:8200`; `POST /2010-04-01/Accounts/{AccountSid}/Messages.json`; disabled when bind is empty | Shared mode uses an environment-scoped credential as Basic Auth password and checks transport; standalone uses configured Twilio credentials when present. The listener itself serves HTTP. | Messaging: M1.5, M1.9, M4.1–M4.2; SDK, authentication, scope and failure cases. |
| Observed-client SMS capture, `server.ListenOurSMS` | `127.0.0.1:8201`; `POST /msgs/sms`; shared local-account mode only; disabled when bind is empty | Scoped developer bearer credential over direct loopback; remote clients require TLS terminated by a proxy connecting over loopback. No SMS forwarding or callbacks. | Messaging: M4.7; [local contract and failure evidence](senaei-sms-verification.md); deployment transport remains M1.9. |
| Webhook capture, `server.ListenWebhookCapture` | `[::]:8300`; any path/method; disabled when bind is empty | Shared mode requires scoped write credential and transport checks; standalone behavior is configuration-dependent. | Messaging/security: M1.5, M1.8–M1.9, M4.3; method/body/header, scope and size tests. |
| POP3, `internal/pop3.Run` | `[::]:1110` but starts only with credentials and a nonempty bind; optional TLS | Existing POP3 credentials cannot be combined with shared local authentication; shared environment-scoped POP3 is not established. | Compatibility: M3.5–M3.6; protocol, credentials, TLS, disabled/shared-mode checks. |
| Prometheus, `internal/prometheus` | Disabled when unset; `true` integrates `/metrics`; a bind address starts a separate HTTP server. | The separate listener has no application authentication and is restricted to a resolved loopback address in shared mode. Integrated shared metrics require a system-administrator session. Standalone retains its configurable bind. | Operations/security: M1.9, M7.1; [local boundary](prometheus-security-verification.md) and [selected accuracy](prometheus-accuracy-verification.md) checks pass; deployment, concurrent bulk deletion and privacy remain open. |

## UI and public exceptions

The main router registers `/`, `/projects`, `/groups`, `/search`, `/sms`, `/sms/search`, `/webhooks`, `/webhooks/search`, `/view/*`, `/sms/view/*`, `/webhooks/view/*`, `/view/latest`, `/view/{id}.html`, `/view/{id}.txt`, `/proxy`, `/dist/*`, and `/api/*` static-documentation fallback. It also registers `/favicon.ico`, `/favicon.svg`, `/mim-logo.png`, `/messagepit.svg` and `/notification.png`, plus a trailing-slash redirect for a non-root webroot. `server/pwa.go` adds exact GET/HEAD routes for `/manifest.webmanifest`, `/service-worker.js`, `/pwa-icon-192.png` and `/pwa-icon-512.png`; the exact logo and SVG favicon are also public GET/HEAD assets under local authentication. `/livez` and `/readyz` bypass the local session wrapper. The `/auth/login`, `/auth/logout` and `/auth/signed-out` handlers are provided by `internal/websession`; `/auth/callback` returns not found. Unknown or unsafe methods are not implicitly public merely because a nearby path is public.

**Owner:** UI/identity. **Checks:** M1.1–M1.2, M1.6, M1.8, M6.4 and M6.10. Verify authorization and browser behavior for each route, including direct links, content preview, static fallback, webroot, sign-out and offline access. The PWA worker stores only notification preference metadata and does not cache captured data.

## Management API route declarations

These 69 declarations were enumerated from `server.apiRoutes` at the candidate above. They describe registrations, not a claim that every listed method has completed its authorization or failure tests. `Accounts` maps to M1.1–M1.2; `Projects` to M1.3–M1.4; `Scoped records` to M1.5–M1.8 and the owning channel/AI/notification milestone; `Audit` to M7.1; `Legacy API` to M1.3, M1.6, M3.5 and standalone compatibility. Handler functions under `server/apiv1` own route behavior.

| Method | Webroot-relative path | Handler | Review owner |
| --- | --- | --- | --- |
| GET | `/api/v1/me` | `apiv1.CurrentUser` | Accounts |
| GET, POST | `/api/v1/local-users` | `apiv1.LocalUsers` | Accounts |
| DELETE | `/api/v1/local-users/{username}` | `apiv1.DisableLocalUser` | Accounts |
| POST | `/api/v1/local-users/{username}/password` | `apiv1.ResetLocalPassword` | Accounts |
| POST | `/api/v1/local-password` | `apiv1.LocalPassword` | Accounts |
| GET, POST | `/api/v1/groups` | `apiv1.Groups` | Projects |
| DELETE | `/api/v1/groups/{id}` | `apiv1.DeleteGroup` | Projects |
| GET, POST, DELETE | `/api/v1/groups/{id}/members` | `apiv1.GroupMembers` | Projects |
| GET, POST | `/api/v1/groups/{id}/projects` | `apiv1.GroupProjects` | Projects |
| GET | `/api/v1/projects/{id}` | `apiv1.ProjectDetails` | Projects |
| GET, POST | `/api/v1/projects/{id}/environments` | `apiv1.ProjectEnvironments` | Projects |
| GET, POST, DELETE | `/api/v1/projects/{id}/members` | `apiv1.ProjectMembers` | Projects |
| GET | `/api/v1/environments/{env}/{kind:messages&#124;sms&#124;webhooks}` | `apiv1.EnvironmentMessages` | Scoped records |
| GET | `/api/v1/environments/{env}/{kind:messages&#124;sms&#124;webhooks}/{record}` | `apiv1.EnvironmentMessage` | Scoped records |
| DELETE | `/api/v1/environments/{env}/{kind:messages&#124;sms&#124;webhooks}/{record}` | `apiv1.DeleteEnvironmentMessage` | Scoped records |
| GET | `/api/v1/environments/{env}/{kind:messages&#124;sms}/{record}/otp` | `apiv1.EnvironmentVerificationCode` | Scoped records |
| GET | `/api/v1/environments/{env}/{kind:messages&#124;sms}/{record}/simulation` | `apiv1.EnvironmentSimulation` | Scoped records |
| GET, POST | `/api/v1/environments/{env}/tokens` | `apiv1.EnvironmentTokens` | Scoped records |
| DELETE | `/api/v1/environments/{env}/tokens/{token}` | `apiv1.RevokeEnvironmentToken` | Scoped records |
| GET | `/api/v1/environments/{env}/ai` | `apiv1.EnvironmentAIStatus` | Scoped records |
| GET, PUT | `/api/v1/environments/{env}/retention` | `apiv1.EnvironmentRetention` | Scoped records |
| GET | `/api/v1/environments/{env}/correlations/{correlation}` | `apiv1.EnvironmentCorrelation` | Scoped records |
| GET | `/api/v1/environments/{env}/correlations/{correlation}/timeline` | `apiv1.EnvironmentCorrelationTimeline` | Scoped records |
| GET | `/api/v1/environments/{env}/correlations/{correlation}/otp` | `apiv1.EnvironmentCorrelationCode` | Scoped records |
| GET | `/api/v1/environments/{env}/search` | `apiv1.EnvironmentSearch` | Scoped records |
| GET | `/api/v1/environments/{env}/events` | `apiv1.EnvironmentEvents` | Scoped records |
| GET, POST, DELETE | `/api/v1/environments/{env}/otp-notifications` | `apiv1.EnvironmentOTPPush` | Scoped records |
| POST | `/api/v1/environments/{env}/{kind:messages&#124;sms&#124;webhooks}/{record}/summary` | `apiv1.EnvironmentSummary` | Scoped records |
| GET | `/api/v1/audit` | `apiv1.AuditEvents` | Audit |
| GET | `/api/v1/environments/{env}/{kind:messages}/{record}/raw` | `apiv1.EnvironmentMessageRaw` | Scoped records |
| GET | `/api/v1/environments/{env}/{kind:messages}/{record}/headers` | `apiv1.EnvironmentMessageHeaders` | Scoped records |
| GET | `/api/v1/environments/{env}/{kind:messages}/{record}/html-check` | `apiv1.EnvironmentHTMLCheck` | Scoped records |
| GET | `/api/v1/environments/{env}/{kind:messages}/{record}/part/{partID}` | `apiv1.EnvironmentAttachment` | Scoped records |
| GET | `/api/v1/messages` | `apiv1.GetMessages` | Legacy API |
| PUT | `/api/v1/messages` | `apiv1.SetReadStatus` | Legacy API |
| DELETE | `/api/v1/messages` | `apiv1.DeleteMessages` | Legacy API |
| GET | `/api/v1/search` | `apiv1.Search` | Legacy API |
| DELETE | `/api/v1/search` | `apiv1.DeleteSearch` | Legacy API |
| POST | `/api/v1/send` | `apiv1.SendMessageHandler` | Legacy API |
| GET | `/api/v1/tags` | `apiv1.GetAllTags` | Legacy API |
| PUT | `/api/v1/tags` | `apiv1.SetMessageTags` | Legacy API |
| PUT | `/api/v1/tags/{tag}` | `apiv1.RenameTag` | Legacy API |
| DELETE | `/api/v1/tags/{tag}` | `apiv1.DeleteTag` | Legacy API |
| GET | `/api/v1/message/{id}/part/{partID}` | `apiv1.DownloadAttachment` | Legacy API |
| GET | `/api/v1/message/{id}/part/{partID}/thumb` | `apiv1.Thumbnail` | Legacy API |
| GET | `/api/v1/message/{id}/headers` | `apiv1.GetHeaders` | Legacy API |
| GET | `/api/v1/message/{id}/raw` | `apiv1.DownloadRaw` | Legacy API |
| POST | `/api/v1/message/{id}/release` | `apiv1.ReleaseMessage` | Legacy API |
| GET | `/api/v1/message/{id}/html-check` | `apiv1.HTMLCheck` | Legacy API |
| GET | `/api/v1/message/{id}/link-check` | `apiv1.LinkCheck` | Legacy API |
| GET | `/api/v1/message/{id}/sa-check` | `apiv1.SpamAssassinCheck` | Legacy API |
| GET | `/api/v1/message/{id}` | `apiv1.GetMessage` | Legacy API |
| GET | `/api/v1/info` | `apiv1.AppInfo` | Legacy API |
| GET | `/api/v1/webui` | `apiv1.WebUIConfig` | Legacy API |
| GET | `/api/v1/swagger.json` | `inline` | UI/identity and API documentation; available to signed-in local users |
| GET | `/api/v1/chaos` | `apiv1.GetChaos` | Legacy API |
| PUT | `/api/v1/chaos` | `apiv1.SetChaos` | Legacy API |
| GET | `/api/v1/sms/search` | `apiv1.SearchSMSMessages` | Legacy API |
| GET | `/api/v1/sms/messages` | `apiv1.GetSMSMessages` | Legacy API |
| DELETE | `/api/v1/sms/messages` | `apiv1.DeleteAllSMS` | Legacy API |
| GET | `/api/v1/sms/message/{id}` | `apiv1.GetSMSMessage` | Legacy API |
| DELETE | `/api/v1/sms/message/{id}` | `apiv1.DeleteSMSMessage` | Legacy API |
| PUT | `/api/v1/sms/message/{id}/read` | `apiv1.MarkSMSRead` | Legacy API |
| GET | `/api/v1/webhooks/search` | `apiv1.SearchWebhookRequests` | Legacy API |
| GET | `/api/v1/webhooks` | `apiv1.GetWebhooks` | Legacy API |
| DELETE | `/api/v1/webhooks` | `apiv1.DeleteAllWebhooks` | Legacy API |
| GET | `/api/v1/webhook/{id}` | `apiv1.GetWebhook` | Legacy API |
| DELETE | `/api/v1/webhook/{id}` | `apiv1.DeleteWebhook` | Legacy API |
| GET | `/api/events` | `inline` | Legacy API |

In addition, conditional integrated `/metrics` and the `/api/v1/*` OPTIONS fallback are registered in `apiRoutes`. Later scoped incoming [SMS](simulated-inbound-sms-workflow.md) and [email](simulated-inbound-email-workflow.md) routes require environment write access and independently approved destinations. The separate Prometheus listener and the public/PWA/UI registrations are listed above. Dedicated provider listeners do not pass through this router.

## Outbound and local data paths

| Surface | Data and boundary | Owner and next verification |
| --- | --- | --- |
| SQLite/rqlite, `internal/storage` | Captured message content, attachments, users/password hashes, grants, environment ownership, token hashes, audit and settings; temporary databases and WAL files can exist. | Storage: M2.1–M2.3; migration, permissions, backup/restore, cleanup and disk-failure tests. |
| Browser/session and PWA | Session cookie and in-memory session lifetime; browser UI settings in local storage; notification enabled/scope/activation metadata in IndexedDB; no OTP or captured body in the service-worker cache. | Identity/UI: M1.1–M1.2, M6.4, M6.10–M6.11; expiry, sign-out, offline, device loss and actual mobile checks. |
| AI, `internal/ai` | Explicitly selected capture fields can leave for an administrator-approved provider; credentials come from protected operator configuration. | AI/security: M6.1, M6.7–M6.9; scope, disclosure, injection, no-egress and provider failure tests. |
| Web Push, `internal/push` and `server/apiv1/push*` | Opt-in code plus scope identifiers are encrypted to browser push services, with bounded TTL and in-memory session-bound subscriptions; device notifications may reveal codes on a lock screen. Its sender uses the shared inspection dialer without the internal-address override and additionally restricts provider hostnames. | Notifications/security: M6.11; destination policy, encryption, revocation, races, actual browser/provider/device delivery and cleanup. |
| SMTP relay/release/forwarding, `internal/smtpd/relay.go`, `internal/smtpd/forward.go`, `server/apiv1/release.go` | Optional configured relay or forwarding can transmit email externally; do not assume all paths are capture-only when these are configured. Scoped captures do not trigger legacy forwarding or relay. | Messaging/operations: M1.9, M3.1, M7.1; explicit enablement, destination, auth, audit and failure tests with synthetic receivers. |
| Email/SMS callbacks, `server/webhook`, `internal/twilio`, `internal/emailcallback` | Standalone callbacks can use configured or submitted URLs. Scoped SMS status, incoming SMS, email events and incoming email use separate administrator-managed destination policies; incoming messages include their contents and incoming email includes original headers and attachments. | Messaging/security: M4.4–M4.6, M4.10; see [SMS recovery](durable-sms-callback-workflow.md), [incoming SMS](simulated-inbound-sms-workflow.md), [email event](scoped-email-event-workflow.md) and [incoming email](simulated-inbound-email-workflow.md) evidence. Broader provider, deployment and clustered behavior remain open. |
| HTML/CSS/link inspection and screenshot proxy | User-supplied content can cause HTTP requests. The dialer blocks selected internal and special-purpose destinations by default with a configurable inspection override. The [range and loopback DNS evidence](inspection-network-verification.md) is not an exhaustive network policy. | Security: M1.8–M1.9; custom translation, organization-specific routing, malicious fixtures, deployment DNS and remaining redirect and timeout tests. |
| SpamAssassin, updater, metrics and optional external services | Configured spam checks, release/version checks and metrics create additional network or local endpoints; no external access is implied by this inventory. | Operations: M1.9, M7.1 and dependency review; document actual endpoints and disablement, egress and error behavior. |
| Logs, TLS, local key material and artifacts | Runtime logs, temporary Unix sockets/certificates, configured TLS files, AI provider catalog/credential variables, VAPID private key and generated reports need restricted handling; no values are recorded here. | Operations/security: M1.8–M1.9, M2.2, M7.1; redaction, permissions, retention and cleanup. |

## Evidence and known open work

The current local suite includes local account isolation, role grants, scoped ingest, search/attachments, WebSocket rechecks, OTP, AI provider selection, Web Push and PWA route tests. These are useful focused evidence, not a complete authorization matrix. The release gates for real GitLab, mobile installation/push providers, Arabic/RTL, recovery, comprehensive cross-project access and Mailpit comparison remain open. M0.6 records ownership and next checks for the discovered surface; M1 and later milestones still own proof of behavior.
