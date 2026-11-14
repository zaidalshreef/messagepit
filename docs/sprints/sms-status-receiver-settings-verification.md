# SMS status receiver settings

Date: 14 November 2026. Starting candidate: `4bda94f`. Workspace administrators can now approve SMS status callback receivers per environment in Settings. The existing local simulation and signature behavior are unchanged; the [status callback reference](https://www.twilio.com/docs/messaging/guides/track-outbound-message-status) describes the client workflow.

- **PASS:** focused open and local-account checks cover approval, stale writes, project-administrator denial, environment and incoming-SMS policy separation, unapproved destinations, operator-file precedence, persistence and migration cleanup. With no status policy, captures continue while the requested callback remains disabled.
- **PASS:** synthetic callbacks followed the queued, sent and delivered sequence. Local-account requests included the existing signature header; open-workspace requests without a signing key were unsigned. Removing approval after an in-flight request blocked its retry and new callback requests; restoring approval allowed a new sequence to finish.
- **PASS:** an injected queue-write failure returned a generic error and rolled back the associated capture; after repair, a new callback succeeded. Existing file-backed signature, revocation and incoming-SMS tests, focused frontend lint, an isolated frontend build and OpenAPI validation passed.

The first request can already have reached the receiver before approval is removed. The URL and callback fields are stored in the workspace database. These checks do not establish carrier delivery, deployed-client compatibility, browser interaction, multi-instance behavior or full regression acceptance.
