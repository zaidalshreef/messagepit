# MIM DevLab shared-mode permission matrix

Initial source reviewed: `2634e7794b857cc08e66edd4f842c671de2d10c7`; the observed-client SMS listener added at `bb8f5b2` is recorded separately below. This is the source-derived contract to test, not a claim that every handler already has complete positive, negative or long-lived-connection evidence. The [runtime surface inventory](runtime-surface-inventory.md) records owners and planned checks. Management routes below are relative to `MP_WEBROOT`.

## Principals and rules

- **System administrator (S):** an active local account marked administrator. It can administer the instance and bypass explicit project role grants. It is distinct from a project administrator.
- **Group member (G):** a signed-in local account explicitly added to a group. Group membership alone does not grant any project or environment access.
- **Project viewer (V), developer (D), administrator (A):** active local users with an explicit role on the owning project. Viewer has `ReadMessages`; developer adds `WriteMessages`; project administrator adds `ManageProject` and `ManageMembers`. Unknown roles and permissions are denied by `internal/access/roles.go`.
- **Service viewer (TV) and service developer (TD):** non-expired, non-revoked credentials bound to one environment. Issuance accepts only viewer or developer, with a maximum lifetime of 24 hours; admin service credentials are rejected. Bearer access to the main API is restricted to environment paths over TLS or a direct loopback connection. Capture endpoints require a developer credential. A service token does not represent a browser session.
- **Anonymous:** no local session and no valid service credential. In shared mode it cannot use the management API. Exact public assets, health and local sign-in are described below.

A policy entry assumes that the request targets the group/project/environment actually granted to that identity. Other projects or environments are denied; many scoped handlers deliberately return not-found responses. Same-origin checks apply to unsafe browser-session requests and browser WebSocket upgrades. These rules do not override individual feature availability, record ownership, validation or transport requirements. The online password-reset and disable operations apply to non-administrator accounts; administrator recovery is an offline operator action.

## Policy codes for the route list

| Code | Local session | Service credential | Scope or additional condition |
| --- | --- | --- | --- |
| `S` | System administrator only | Denied | Instance account/group management, audit or legacy mailbox/API. Ordinary project administrators do not inherit instance access. |
| `U` | Any active local user, including S | Denied | Own identity/password or the caller's visible groups. |
| `G` | S or member of the named group | Denied | Group-member list. |
| `G*` | S or member of the named group | Denied | Project list is filtered to explicitly granted projects for non-system users. |
| `PR` | S or V/D/A of the named project | Denied | Project metadata, environment list and project member list. |
| `M` | S or A of the named project | Denied | Environment/project management; service credentials cannot have an administrator role. |
| `R` | S or V/D/A of the owning project | TV or TD for the same environment | Read/search, capture detail/OTP/simulation, event stream, AI status or explicitly requested summary. An AI summary can cause outbound content disclosure to the selected approved provider. |
| `W` | S or D/A of the owning project | TD for the same environment | Write or delete permitted scoped data, including an explicitly requested incoming SMS simulation. The simulation sends its body to an administrator-approved receiver. |
| `O` | S or V/D/A of the owning project | Denied | OTP notification settings require an active local browser session and configured Web Push for enablement. |

## Management API declarations

The original inventory covered 69 explicit `server.apiRoutes` declarations; selected later additions are recorded below. Consult the current router for the complete set of routes. The Swagger document is available to active local users; the instance-wide WebSocket remains restricted to S in shared mode. `R` and `W` require a matching environment, and a specific record operation also checks record ownership.

| Method | Path | Handler | Policy |
| --- | --- | --- | --- |
| GET | `/api/v1/me` | `CurrentUser` | `U` |
| GET | `/api/v1/local-users` | `LocalUsers` | `S` |
| POST | `/api/v1/local-users` | `LocalUsers` | `S` |
| DELETE | `/api/v1/local-users/{username}` | `DisableLocalUser` | `S` |
| POST | `/api/v1/local-users/{username}/password` | `ResetLocalPassword` | `S` |
| POST | `/api/v1/local-password` | `LocalPassword` | `U` |
| GET | `/api/v1/groups` | `Groups` | `U` |
| POST | `/api/v1/groups` | `Groups` | `S` |
| DELETE | `/api/v1/groups/{id}` | `DeleteGroup` | `S` |
| GET | `/api/v1/groups/{id}/members` | `GroupMembers` | `G` |
| POST | `/api/v1/groups/{id}/members` | `GroupMembers` | `S` |
| DELETE | `/api/v1/groups/{id}/members` | `GroupMembers` | `S` |
| GET | `/api/v1/groups/{id}/projects` | `GroupProjects` | `G*` |
| POST | `/api/v1/groups/{id}/projects` | `GroupProjects` | `S` |
| GET | `/api/v1/projects/{id}` | `ProjectDetails` | `PR` |
| GET | `/api/v1/projects/{id}/environments` | `ProjectEnvironments` | `PR` |
| POST | `/api/v1/projects/{id}/environments` | `ProjectEnvironments` | `M` |
| GET | `/api/v1/projects/{id}/members` | `ProjectMembers` | `PR` |
| POST | `/api/v1/projects/{id}/members` | `ProjectMembers` | `M` |
| DELETE | `/api/v1/projects/{id}/members` | `ProjectMembers` | `M` |
| GET | `/api/v1/environments/{env}/{kind:messages&#124;sms&#124;webhooks}` | `EnvironmentMessages` | `R` |
| GET | `/api/v1/environments/{env}/{kind:messages&#124;sms&#124;webhooks}/{record}` | `EnvironmentMessage` | `R` |
| DELETE | `/api/v1/environments/{env}/{kind:messages&#124;sms&#124;webhooks}/{record}` | `DeleteEnvironmentMessage` | `W` |
| GET | `/api/v1/environments/{env}/mock-rules` | `EnvironmentHTTPMocks` | `R` |
| POST | `/api/v1/environments/{env}/mock-rules` | `EnvironmentHTTPMocks` | `W` |
| PUT | `/api/v1/environments/{env}/mock-rules/{rule}` | `UpdateEnvironmentHTTPMock` | `W` |
| DELETE | `/api/v1/environments/{env}/mock-rules/{rule}` | `DeleteEnvironmentHTTPMock` | `W` |
| GET | `/api/v1/environments/{env}/webhooks/{record}/body` | `EnvironmentWebhookBody` | `R` |
| POST | `/api/v1/environments/{env}/webhooks/{record}/assert-json` | `EnvironmentWebhookJSONAssertion` | `R` |
| POST | `/api/v1/environments/{env}/webhooks/{record}/assert-header` | `EnvironmentWebhookHeaderAssertion` | `R` |
| GET | `/api/v1/environments/{env}/{kind:messages&#124;sms}/{record}/otp` | `EnvironmentVerificationCode` | `R` |
| GET | `/api/v1/environments/{env}/{kind:messages&#124;sms}/{record}/simulation` | `EnvironmentSimulation` | `R` |
| POST | `/api/v1/environments/{env}/sms/incoming` | `EnvironmentSimulatedInboundSMS` | `W` and a separate approved destination |
| POST | `/api/v1/environments/{env}/messages/{record}/incoming` | `EnvironmentSimulatedIncomingEmail` | `W`, owned capture and a separate approved destination |
| GET | `/api/v1/environments/{env}/sms/{record}/callback` | `EnvironmentSMSCallbackReport` | `R` |
| GET | `/api/v1/environments/{env}/messages/{record}/callback` | `EnvironmentEmailCallbackActivity` | `R` |
| GET | `/api/v1/environments/{env}/tokens` | `EnvironmentTokens` | `M` |
| POST | `/api/v1/environments/{env}/tokens` | `EnvironmentTokens` | `M` |
| DELETE | `/api/v1/environments/{env}/tokens/{token}` | `RevokeEnvironmentToken` | `M` |
| GET | `/api/v1/environments/{env}/ai` | `EnvironmentAIStatus` | `R` |
| GET | `/api/v1/environments/{env}/retention` | `EnvironmentRetention` | `R` |
| PUT | `/api/v1/environments/{env}/retention` | `EnvironmentRetention` | `M` |
| GET | `/api/v1/environments/{env}/correlations/{correlation}` | `EnvironmentCorrelation` | `R` |
| POST | `/api/v1/environments/{env}/correlations/{correlation}/observations` | `EnvironmentCorrelationObservation` | `R` |
| GET, DELETE | `/api/v1/environments/{env}/correlations/{correlation}/observations/{observation}` | `EnvironmentCorrelationObservation` | `R` (same creating identity) |
| GET | `/api/v1/environments/{env}/correlations/{correlation}/timeline` | `EnvironmentCorrelationTimeline` | `R` |
| GET | `/api/v1/environments/{env}/correlations/{correlation}/otp` | `EnvironmentCorrelationCode` | `R` |
| GET | `/api/v1/environments/{env}/search` | `EnvironmentSearch` | `R` |
| GET | `/api/v1/environments/{env}/events` | `EnvironmentEvents` | `R` |
| GET | `/api/v1/environments/{env}/otp-notifications` | `EnvironmentOTPPush` | `O` |
| POST | `/api/v1/environments/{env}/otp-notifications` | `EnvironmentOTPPush` | `O` |
| DELETE | `/api/v1/environments/{env}/otp-notifications` | `EnvironmentOTPPush` | `O` |
| POST | `/api/v1/environments/{env}/{kind:messages&#124;sms&#124;webhooks}/{record}/summary` | `EnvironmentSummary` | `R` |
| GET | `/api/v1/audit` | `AuditEvents` | `S` |
| GET | `/api/v1/environments/{env}/{kind:messages}/{record}/raw` | `EnvironmentMessageRaw` | `R` |
| GET | `/api/v1/environments/{env}/{kind:messages}/{record}/headers` | `EnvironmentMessageHeaders` | `R` |
| GET | `/api/v1/environments/{env}/{kind:messages}/{record}/html-check` | `EnvironmentHTMLCheck` | `R` |
| GET | `/api/v1/environments/{env}/{kind:messages}/{record}/part/{partID}` | `EnvironmentAttachment` | `R` |
| GET | `/api/v1/messages` | `GetMessages` | `S` |
| PUT | `/api/v1/messages` | `SetReadStatus` | `S` |
| DELETE | `/api/v1/messages` | `DeleteMessages` | `S` |
| GET | `/api/v1/search` | `Search` | `S` |
| DELETE | `/api/v1/search` | `DeleteSearch` | `S` |
| POST | `/api/v1/send` | `SendMessageHandler` | `S` |
| GET | `/api/v1/tags` | `GetAllTags` | `S` |
| PUT | `/api/v1/tags` | `SetMessageTags` | `S` |
| PUT | `/api/v1/tags/{tag}` | `RenameTag` | `S` |
| DELETE | `/api/v1/tags/{tag}` | `DeleteTag` | `S` |
| GET | `/api/v1/message/{id}/part/{partID}` | `DownloadAttachment` | `S` |
| GET | `/api/v1/message/{id}/part/{partID}/thumb` | `Thumbnail` | `S` |
| GET | `/api/v1/message/{id}/headers` | `GetHeaders` | `S` |
| GET | `/api/v1/message/{id}/raw` | `DownloadRaw` | `S` |
| POST | `/api/v1/message/{id}/release` | `ReleaseMessage` | `S` |
| GET | `/api/v1/message/{id}/html-check` | `HTMLCheck` | `S` |
| GET | `/api/v1/message/{id}/link-check` | `LinkCheck` | `S` |
| GET | `/api/v1/message/{id}/sa-check` | `SpamAssassinCheck` | `S` |
| GET | `/api/v1/message/{id}` | `GetMessage` | `S` |
| GET | `/api/v1/info` | `AppInfo` | `S` |
| GET | `/api/v1/webui` | `WebUIConfig` | `S` |
| GET | `/api/v1/swagger.json` | `inline` | `U` |
| GET | `/api/v1/chaos` | `GetChaos` | `S` |
| PUT | `/api/v1/chaos` | `SetChaos` | `S` |
| GET | `/api/v1/sms/search` | `SearchSMSMessages` | `S` |
| GET | `/api/v1/sms/messages` | `GetSMSMessages` | `S` |
| DELETE | `/api/v1/sms/messages` | `DeleteAllSMS` | `S` |
| GET | `/api/v1/sms/message/{id}` | `GetSMSMessage` | `S` |
| DELETE | `/api/v1/sms/message/{id}` | `DeleteSMSMessage` | `S` |
| PUT | `/api/v1/sms/message/{id}/read` | `MarkSMSRead` | `S` |
| GET | `/api/v1/webhooks/search` | `SearchWebhookRequests` | `S` |
| GET | `/api/v1/webhooks` | `GetWebhooks` | `S` |
| DELETE | `/api/v1/webhooks` | `DeleteAllWebhooks` | `S` |
| GET | `/api/v1/webhook/{id}` | `GetWebhook` | `S` |
| DELETE | `/api/v1/webhook/{id}` | `DeleteWebhook` | `S` |
| GET | `/api/events` | `inline` | `S` |

## Other routes, listeners and modes

| Surface | Shared-mode policy and constraints |
| --- | --- |
| Local sign-in, sign-out and signed-out pages | Sign-in page is public over TLS or direct loopback; sign-in and sign-out mutations require the configured origin. Sign-out revokes its session. Local account recovery is a stopped-server operator command, not a public route. |
| Health and PWA assets | `/livez` and `/readyz` bypass the session wrapper. Exact GET/HEAD requests for the manifest, service worker, PWA icons, MIM logo and SVG favicon are public; other methods and paths still pass the usual wrapper. |
| API OPTIONS fallback | `/api/v1/*` has a blank OPTIONS response after the session or service-token wrapper. The non-admin path allowlist and bearer-token path/transport restrictions still apply; an OPTIONS response is not authorization for another method. |
| UI routes, embedded assets, documentation fallback and legacy WebSocket | Browser sessions are required except for the public assets above. Non-admins can reach the project/group shell, selected static assets, and exact GET/HEAD documentation paths `/api/v1/`, `/api/v1/index.html` and `/api/v1/swagger.json`. Legacy instance-wide pages, APIs and `/api/events` remain S-only. Individual project data is fetched through the scoped API. |
| Integrated `/metrics` | Conditional route through the main router; S-only in shared mode because it is outside the non-admin member-path allowlist. |
| Separate Prometheus listener | A configured separate listener runs outside the session wrapper and has no application authentication. Shared mode restricts it to a resolved loopback address; protect any remote proxy. [Local boundary checks](prometheus-security-verification.md) pass; deployment exposure and privacy remain open. |
| SMTP, SendGrid, Twilio, observed-client SMS and webhook capture | Shared capture requires TD for the assigned environment; TV and anonymous clients cannot capture. Protocol-specific authentication, TLS or direct-loopback constraints still apply. Browser/system-administrator identity alone is not a capture credential. Observed-client SMS uses a separate `/msgs/sms` listener; it is not a management route. |
| Twilio message fetch | TV or TD may read only captures belonging to the token's environment and matching the requested Twilio account; credentials are rechecked after reading. Open and standalone modes use their documented environment and authentication settings. The returned delivery status is simulated. |
| POP3 | Legacy POP3 password credentials conflict with shared local authentication; environment-scoped POP3/IMAP is not implemented. |
| Standalone mode | This shared-mode matrix does not apply. Standalone UI/API and provider authentication are configuration-dependent, and a deliberately unauthenticated local setup may expose legacy access on its bound interfaces. Shared account/project handlers require a shared principal. |

## Verification still required

M1.3 defines the declared policy and maps the registered routes. Current app work retains focused checks for local users, projects, environments, service tokens and feature behavior. Broad content/resource hardening (M1.8), remote transport/deployment assurance (M1.9), all remaining AI work (M6.1, M6.7–M6.9) and the complete release matrix (M7) are deferred; existing tests cover selected cases only. The existing AI code and its evidence are preserved for later review. This matrix does not claim exhaustive authorization or production readiness.
