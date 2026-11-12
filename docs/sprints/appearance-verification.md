# Appearance verification

Snapshot: 12 November 2026. These checks used synthetic data in source-mounted local containers, with the appearance change applied on top of `77157e0`. They are not a full accessibility or physical-device audit.

- **Initial failure:** with the existing setting on Auto, a running browser did not follow a switch to the dark system preference. In dark mode an enabled outline button also used dark purple text on a dark surface.
- **Browser rerun — PASS:** Light, Dark and System could be selected from the workspace header. The saved selection survived reload, synchronized between tabs, and updated the existing Settings control. System followed a simulated system change without a reload. A restricted local user could reach the control; sign-in and signed-out pages preserved the browser preference. Keyboard selection worked in a narrow viewport.
- **Running preview recheck — PASS:** on the local preview, selecting Dark changed the workspace background and remained selected after a reload; selecting Light then changed the workspace background immediately.
- **Current-source recheck — PASS:** a fresh source-mounted local application was checked on the Projects page in Chromium. Light and Dark each applied immediately and survived reload; System followed simulated light and dark device preferences without reload. The isolated application container was removed after the check.
- **Arabic appearance recheck — PASS:** on the current source based on `a5a324e`, Light and Dark survived reload in the project workspace; System followed simulated device changes without reload. Both modes were also inspected in Arabic at 390 pixels without horizontal page overflow or console errors. An initial build used a dependency tree outside a directory named `node_modules` and failed module resolution; using the existing correctly named tree passed the build and lint checks. This is not a full accessibility or physical-device audit.
- **Visual checks — PASS for the inspected screens:** the workspace and sign-in screens were checked at desktop and 390-pixel widths. The selected dark outline button text measured approximately 11.9:1 against its card and the dark primary button approximately 9.2:1. These examples do not establish contrast for every component or state.
- **Offline page — PASS:** the first check used an older embedded service worker and still showed the old light page under a dark system preference. After starting the updated application, an offline navigation returned the generic 503 page and its colors followed simulated dark and light system preferences. The offline page does not use an explicitly saved app preference.
- **Automated checks — PASS:** the production frontend build, targeted ESLint and Prettier checks, `go test -count=1 ./...`, `go vet ./...`, and focused race tests for the public appearance asset and local sign-in passed. The authentication-page tests verify that each page uses a matching fresh CSP nonce.

The browser checks used one local Chromium environment and simulated mobile dimensions. Physical mobile devices, other browsers, screen readers, complete color contrast, Arabic/RTL workflows, and formal MIM brand approval remain open under the broader UI and PWA milestones.

## API documentation appearance

- **Initial failure:** the API documentation remained light when the workspace was set to Dark.
- **Browser rerun — PASS for inspected views:** in local Chromium, the documentation followed Light and Dark selections across tabs, retained Light after reload, and followed simulated system theme changes without a reload. Desktop and 390-pixel views were inspected; the narrow page did not overflow horizontally. No browser console errors or warnings were reported for the inspected documentation view.
- **Automated checks — PASS:** the frontend build, targeted ESLint and Prettier checks, full Go test suite and `go vet ./...` passed. A focused server test covers versioned documentation scripts and matching CSP nonces at the root and a subpath.

These checks do not establish complete contrast coverage, testing in other browsers, or physical-device behavior.
