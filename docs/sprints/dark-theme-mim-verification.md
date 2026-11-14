# Dark theme color update

14 November 2026. The dark theme uses charcoal and gray surfaces with turquoise actions and selections. The colors reference the [archived 2021 MIM brand guidelines](https://new.wasmenia.com/en/brands/ministry-of-industry-and-mineral-resources/guidelines/13ed42ac-8f9b-4029-9c61-9999f91c9808), which list `#1a1a1a`, `#e6e6e6`, `#b3b3b3`, `#1ad9c7` and `#66d6c7`. The current ministry identity page timed out during this check; this is not formal brand approval.

- The application workspace, local sign-in and sign-out styles, and API documentation use the new dark palette. The existing light and system choices remain available.
- A disposable local-account instance and Chromium browser confirmed the dark colors on sign-in, workspace and settings, the dark API-documentation attributes, and the light-mode switch. At 390 pixels, the checked Arabic settings page remained RTL without horizontal overflow. No screenshots were generated.
- Computed contrast for the chosen opaque colors is approximately 13.9:1 for body text on the canvas, 7.2:1 for muted text on a surface, 8.6:1 for the accent on a surface and 9.1:1 for primary-button text. These checks are not a complete accessibility audit.
- The frontend build, targeted documentation-script lint and local account package checks passed. The first lint invocation from the source tree could not resolve its dependencies; the rerun used the existing dependency cache in a disposable copy and passed. The design detector returned a nonzero result with advisories and warnings across the existing stylesheet and authentication styles; it was not a complete design audit. The intentional new dark interaction colors are recorded in `DESIGN.md`.

The already-running preview processes were not restarted, so they may continue to show an older bundle until restarted. Broader browser, device and accessibility coverage remains open.
