# Automatic cleanup: Arabic and save recovery verification

The existing environment cleanup form is available in English and Arabic/RTL. It keeps the existing environment authorization and cleanup range: zero disables cleanup; values from one hour to 365 days enable it. Decimal hours are rounded to the nearest second. The form prevents saving until the current environment's setting loads, reports validation and access failures separately, and offers retry after load failure. Status and error messages use existing semantic alert styles in both themes.

A lost, server-error, timeout, rate-limit, or unexpected success response does not claim that the save failed or succeeded. The form reloads the setting from the server, shows the loaded value, and asks the user to review it. If reload fails, editing and saving stay disabled until a reload succeeds. Responses from an earlier environment cannot update the newly selected one. If the user switches away and back while a save is pending, the form reloads after the old request completes.

A reload is a point-in-time observation: an earlier request can still complete after a network failure, and another client can change the setting. The existing API has no version or concurrency token, so this UI does not promise ordering or prove which request produced a value.

## Focused evidence

- **FAIL, then PASS:** On the base commit, `environment-retention-lost-save.browser.js` timed out after 5 seconds waiting for the unknown-outcome message after a synthetic committed PUT lost its response. The unchanged assertion passed after the change and again on the final candidate.
- **PASS:** `environment-retention-arabic.browser.js` used a disposable local-account instance and real synthetic settings for English/Arabic switching, keyboard use, invalid and fractional inputs, zero disable, confirmed 400/403 rejection, a committed lost response, an uncommitted 503 response, unexpected 2xx, failed reload and retry, delayed saves while switching environment and switching back, and viewer denial. It covered 320 px RTL dark mode and measured light/dark heading, control, error, and success contrast. The original dark error text measured 3.33:1; existing semantic alert styles measured 7.15:1 for error and 7.67:1 for success in that synthetic browser session.
- **PASS:** The adjacent `environment-credentials-arabic.browser.js` fixture passed on a second synthetic instance after updating its old English-only cleanup assertion to require the translated RTL panel.
- **PASS:** `npm run build`, focused ESLint and Prettier, `git diff --check`, and the Impeccable detector.

Browser commands, with the disposable application running locally on the ports named by each fixture:

```sh
npm_config_offline=true PLAYWRIGHT_CLI_SESSION=devlab-retention-ar-1115 /Users/zaid/.codex/skills/playwright/scripts/playwright_cli.sh run-code --filename scripts/fixtures/environment-retention-lost-save.browser.js
npm_config_offline=true PLAYWRIGHT_CLI_SESSION=devlab-retention-ar-1115 /Users/zaid/.codex/skills/playwright/scripts/playwright_cli.sh run-code --filename scripts/fixtures/environment-retention-arabic.browser.js
npm_config_offline=true PLAYWRIGHT_CLI_SESSION=devlab-retention-adjacent-1115 /Users/zaid/.codex/skills/playwright/scripts/playwright_cli.sh run-code --filename scripts/fixtures/environment-credentials-arabic.browser.js
```

These checks used Chromium, local HTTP explicitly enabled in disposable containers, and synthetic data only. They do not establish physical-device, native-speaker, cross-browser, or full-platform accessibility coverage. No screenshots or external delivery were used.
