# Integration in settings

Date: 13 November 2026. Starting candidate: `3cfe3ba` plus this change. The user requested moving Integration to Settings; this supersedes the earlier inbox-tab arrangement in the historical [navigation evidence](mailtrap-inspired-integration-ux-verification.md).

Settings links to the selected project's Integration section. The empty inbox and API mocks link to the same guide with the group, project and environment encoded in the URL. Project administrators can open credential settings from the guide; viewers receive instructions to contact an administrator. Switching environments updates the guide and URL.

- **PASS:** In disposable open and local-account workspaces, browser checks covered the Settings entry, project selection, both shortcuts, keyboard focus, environment and project switching, refresh, clipboard success/failure and stale copy feedback, viewer access and denial of an inaccessible project or environment.
- **PASS:** The provider browser flows checked Mailgun, Postmark, MIM SMS and Senaei connection guidance and synthetic captures in an open workspace. Desktop English/light and 320-pixel Arabic/RTL/dark layouts were inspected with no page-level horizontal overflow in the tested flow. Frontend build and lint passed.
- **FAIL, then PASS:** The first open-workspace fixture started in standalone mode and received HTTP 404 for the project API. It was restarted with `MP_OPEN_WORKSPACE=true`; the same focused fixture passed.
- **FAIL, then PASS:** The first local-account fixture expected a newly added environment to sort after the default environment. The fixture was corrected to account for the API's actual sort order and passed on a fresh database. A copy fixture also needed to wait for the destination guide to open; its focused rerun passed.
- **FAIL, then PASS:** The Senaei guide fixture found two identical SMS token examples after MIM SMS guidance was added. Restricting the assertion to the Senaei section resolved the ambiguous locator; the focused rerun passed.
- **PASS:** The existing preview was restarted using its source-mounted development container. An integrity-checked SQLite backup was made before restart; all 23 table contents matched afterward and the Settings endpoint returned HTTP 200.

The browser fixtures use synthetic data and disposable databases. These checks do not establish complete accessibility, cross-browser, physical mobile-device, or real application deployment acceptance. Detailed integration content is not fully translated. The existing preview database and backup are separate from fixture databases.

To repeat the focused browser checks, start fresh source-mounted workspaces on `8045` (local accounts, synthetic administrator password `synthetic-links-admin-password`) and `8048` (open workspace), then run `environment-integration-auth.browser.js`, `environment-integration-copy.browser.js`, and `integration-settings.browser.js` with `playwright-cli run-code`. The fixtures create synthetic groups, projects, environments and accounts; never run them against a shared workspace.
