# Dark theme color update

14 November 2026. The dark theme uses charcoal and gray surfaces with turquoise actions and selections. The colors reference the [archived 2021 MIM brand guidelines](https://new.wasmenia.com/en/brands/ministry-of-industry-and-mineral-resources/guidelines/13ed42ac-8f9b-4029-9c61-9999f91c9808), which list `#1a1a1a`, `#e6e6e6`, `#b3b3b3`, `#1ad9c7` and `#66d6c7`. The current ministry identity page timed out during this check; this is not formal brand approval.

- The application workspace, local sign-in and sign-out styles, and API documentation use the new dark palette. The existing light and system choices remain available.
- A disposable local-account instance and Chromium browser confirmed the dark colors on sign-in, workspace and settings, the dark API-documentation attributes, and the light-mode switch. At 390 pixels, the checked Arabic settings page remained RTL without horizontal overflow. No screenshots were generated.
- Computed contrast for the chosen opaque colors is approximately 13.9:1 for body text on the canvas, 7.2:1 for muted text on a surface, 8.6:1 for the accent on a surface and 9.1:1 for primary-button text. These checks are not a complete accessibility audit.
- The frontend build, targeted documentation-script lint and local account package checks passed. The first lint invocation from the source tree could not resolve its dependencies; the rerun used the existing dependency cache in a disposable copy and passed. The design detector returned a nonzero result with advisories and warnings across the existing stylesheet and authentication styles; it was not a complete design audit. The intentional new dark interaction colors are recorded in `DESIGN.md`.

The already-running preview processes were not restarted, so they may continue to show an older bundle until restarted. Broader browser, device and accessibility coverage remains open.

## Browser and offline surfaces

15 November 2026. A fresh check of the archived 2021 guide confirmed its gray primary palette and restrained turquoise highlight. The ministry's current identity page timed out, so current official approval is still unverified.

- The browser theme color now follows the selected appearance: charcoal in dark mode and the existing purple in light mode. The offline fallback uses charcoal and turquoise in dark system mode and retains its light palette; like before, it follows the system rather than the saved app preference.
- A source-mounted local preview and Chromium confirmed the workspace colors and browser theme color when switching Light, Dark and System. Offline navigation produced the intended 503 page with the expected dark and light colors. This does not verify the mobile browser chrome on a physical device.
- JavaScript syntax, focused ESLint and Prettier checks passed. The first lint setup referenced the source relative to the wrong working directory; using absolute source paths in the disposable dependency workspace passed. No screenshots were generated.

15 November 2026. A new source-mounted, open-workspace preview was started from `06656e00` with a separate temporary database. Chromium confirmed the dark selection persists across reload, with a `#1a1a1a` canvas and `#141716` navigation rail, and the Light selection still works. The served CSS matched the combined frontend build. No screenshot or external delivery was used; the preview's provider listeners were not exercised by this theme check.

## Dark control consistency

15 November 2026. The older preview on port 8025 was still serving the earlier palette. A fresh source-mounted preview on port 8072 uses a separate temporary database and serves the current frontend.

- Dark checkboxes, radio buttons, switches, range controls, active menus and expanded accordions now use the existing gray and turquoise palette. An initial browser check exposed an inactive switch still inheriting Bootstrap's dim icon; its selector was corrected before the final check.
- The frontend build passed. Chromium checked the actual settings switch in both states, representative checkbox, radio, indeterminate, menu and accordion styles, dark-mode persistence, and switching back to the existing light theme. At 390 pixels the settings dialog had no horizontal page overflow. Slider rules were inspected in Chromium's CSSOM; Firefox rendering and physical devices were not tested.
- Calculated contrast was 9.27:1 for the dark check mark on a selected control, 3.69:1 for an unchecked border on the surface, 9.24:1 for expanded accordion text, and 6.98:1 for active menu text. These checks are not a complete accessibility audit. No screenshots were generated.
