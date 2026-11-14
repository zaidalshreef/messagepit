# Captured SMS body update

Date: 14 November 2026. Starting candidate: `32b6ba2`. The [message API](https://www.twilio.com/docs/messaging/api/message-resource#update-a-message-resource) permits clearing a message body with an empty form value. This update changes only the local capture and does not contact a messaging provider.

- **FAIL, then PASS:** the update handler did not exist. Focused SQLite checks now cover standalone, open and local-account workspaces, invalid fields, wrong accounts, viewer denial, scope, repeated updates, preserved segment counts and message lists. Rechecks reject authorization or ownership changes during a request.
- **PASS:** an injected failure while removing pending incoming callback work rolled back the body update. After the failure was removed, retry cleared the body, removed the pending job and marked its report stopped. An injected SQLite migration-marker failure rolled back the new column; retry preserved the older message. A prior direction migration check also passed.
- **PASS:** official Node SDK `twilio@6.3.0` created, cleared, fetched, listed and deleted a synthetic message against isolated standalone SQLite and single-node rqlite instances. The SDK runs preceded the final query-parameter and post-read authorization checks; focused handler tests cover those changes. No external provider was contacted.
- **PASS:** the changed Vue components compiled and passed formatting checks. Browser behavior, the full regression and upgrades of existing rqlite databases remain unverified.

The saved segment count is the simulator's estimate, not carrier billing data. Existing backups, database journals, open browser state, callback work already in flight and external receivers can retain earlier content. A later [local scheduling workflow](sms-scheduling-assessment.md) adds pending-message cancellation; other message updates remain unsupported.

## Native inbox action

Starting candidate: `9b1ebfb`. The project and standalone SMS detail views expose the same local body-clearing behavior, including confirmation and Arabic text.

- **FAIL, then PASS:** focused API tests initially found the native routes missing. They now cover standalone, open and local-account workspaces, viewer denial, environment isolation, preserved segment estimates and the `no-store` response.
- **PASS:** revoking a writer during the scoped update rolled back the body and pending callback job. The subsequent authorized update cleared the body and stopped pending callback work. Existing client update and authorization-recheck tests also passed.
- **PASS:** both changed Vue components compiled, formatting passed, and the focused interface detector reported no findings. An isolated frontend build first failed because the workspace's dependency directory did not contain esbuild; it passed using the existing dependency cache. Browser interaction and the full regression remain unverified for this follow-up.
