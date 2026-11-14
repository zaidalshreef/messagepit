# Client template lifecycle: SDK and shared-editor verification

The same synthetic local-account workspace was driven through the pinned official Postmark Node SDK 5.1.1 and the existing shared template editor. The SDK created a layout and a message template, updated both, renamed the message alias while retaining its numeric identity, removed the association, and deleted each item. The editor showed the created and edited items and reflected deletions after refresh.

The browser scenario checked that an SDK edit makes an already-open editor revision stale: saving the UI draft reports a conflict, keeps the draft, and reloads the client change. It compared the current composed preview with a historical revision's layout snapshot, including historical preview after the original layout was deleted. It also checked that the SDK receives HTTP 422 and error code 1130 when deleting a layout still in use, that explicit subject/layout fields are rejected on a layout, that viewer and cross-environment mutations are denied, and that a deleted numeric client ID is not reused.

## Focused evidence

- **PASS:** `npm run build`; `node --check scripts/fixtures/template-client-lifecycle-sdk.cjs`; focused ESLint with `--max-warnings 0`, Prettier and `git diff --check` for both new fixtures.
- **PASS:** `scripts/fixtures/template-client-lifecycle-ui.browser.js` on the final candidate, with real SDK calls made by `scripts/fixtures/template-client-lifecycle-sdk.cjs`. The bridge binds only to `127.0.0.1:8183`, asserts SDK version 5.1.1, and restricts SDK requests to the synthetic local template API on `127.0.0.1:8181`. Credentials are neither written to disk by the bridge nor printed.
- **Harness correction:** The first SDK create returned a bridge error because its allowlist omitted the SDK's trailing-slash `/templates/` path. The corrected allowlist passed the unchanged browser scenario. The earlier candidate returned 409 for an in-use layout; after the contract was corrected, the final fixture explicitly verified the provider-compatible 422/1130 result. The editor's separate stale-revision conflict remains 409.

With the disposable app listening on `127.0.0.1:8081` (UI) and `127.0.0.1:8181` (email API), and the installed SDK directory available locally, the focused browser run was:

```sh
DEVLAB_POSTMARK_SDK_DIR="$PWD/../postmark-provider-evidence/client" node scripts/fixtures/template-client-lifecycle-sdk.cjs
npm_config_offline=true PLAYWRIGHT_CLI_SESSION=devlab-lifecycle-check-1115 /Users/zaid/.codex/skills/playwright/scripts/playwright_cli.sh open http://127.0.0.1:8081/auth/login --browser chrome
npm_config_offline=true PLAYWRIGHT_CLI_SESSION=devlab-lifecycle-check-1115 /Users/zaid/.codex/skills/playwright/scripts/playwright_cli.sh run-code --filename scripts/fixtures/template-client-lifecycle-ui.browser.js
```

The synthetic app used local HTTP, a local administrator account, and an isolated database; no deployed application, external delivery, external provider account, or screenshot was used. This browser run covers Chromium and local-account mode only. Backend owners separately verify open/standalone behavior, in-flight authorization and concurrency, migration/storage behavior, and client error contracts; these browser results do not establish those broader guarantees.
