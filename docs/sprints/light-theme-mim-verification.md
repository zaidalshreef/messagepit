# Light theme color update

15 November 2026. The light workspace uses white and soft gray surfaces with deep green controls and selections, complementing the existing charcoal and turquoise dark theme. The grays and turquoise are informed by the [archived 2021 MIM brand guide](https://new.wasmenia.com/en/brands/ministry-of-industry-and-mineral-resources/guidelines/13ed42ac-8f9b-4029-9c61-9999f91c9808); the deeper green is an accessible interface adaptation, not a claim of official approval. The current ministry identity page was unavailable during the earlier check.

- The shared workspace, sign-in and signed-out styles, API documentation, browser theme color, PWA manifest and offline fallback use the updated light palette. Dark theme colors remain available.
- The frontend build, JavaScript syntax checks, focused local-account and PWA route tests passed. A disposable local Chromium session checked computed colors for light and dark workspace navigation and sign-in, the light API documentation, and a 390-pixel viewport without horizontal overflow. No screenshots were generated.
- Opaque-color calculations gave approximately 6.4:1 for white primary-button text, 6.8:1 for the active navigation label, 5.1:1 for muted text on the canvas and 15.3:1 for sign-in heading text. These are focused checks, not a complete accessibility or formal brand review.
- The existing internal design-preview sidecar still contains the older mark and palette. Physical devices, other browsers and the requested full platform redesign remain unverified.
