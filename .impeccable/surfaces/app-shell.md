# MIM DevLab application

Mode: operate. Build path: code-first, selected by the user.

## Direction contract

**THESIS:** Keep the active project, environment and captured record visible as one practical workspace.

**OWN-WORLD:** Use the MIM identity as a visual reference: calm neutral surfaces, a deep-plum shell, restrained cyan accents and a new original MIM DevLab product mark. The mark is not the ministry's official emblem.

**STORY:** A developer selects a project and environment, then finds and inspects an authorized capture without leaving its scope.

**FIRST VIEWPORT:** A plum navigation rail identifies the product and links Projects, Inbox and Settings. The inbox displays a compact group, project and environment path; Change reveals the selectors on desktop and mobile.

**FORM:** Scoped, side-by-side project and capture workspace. The replacement direction's printed operate-mode concept seed key was `53405101`. The user explicitly chose a modern, spacious MIM workspace and a code-first build, then requested a new product mark.

**FINISH:** unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, DESIGN.md, and every shipping raster carrying its provenance

## Direction

MIM DevLab is a workbench for finding and testing captured messages. Its visual identity references the Ministry's brand palette, with dark purple `#413258`, cyan and quiet neutrals. The user requested a new product mark, built as a scalable D-shaped form around code brackets; it does not represent a replacement for the ministry's official emblem. IBM Plex Sans and IBM Plex Sans Arabic are the current application fonts.

Dark mode uses the MIM guide's charcoal and gray with turquoise actions, selections and focus. The light workspace retains the existing plum and cyan treatment.

## First viewport

A compact product lockup anchors the plum navigation rail. Projects offers searchable project cards; Inbox keeps group, project and environment context close to captured records, with channel controls and search above a scannable list; Settings contains administration and permitted instance-wide mailboxes. At narrow widths the main destinations remain visible, and the inbox switches between the capture list and selected detail without horizontal page overflow.

## Behavior and quality

Use native, keyboard-accessible buttons, forms, disclosure elements and tabs, with visible focus, clear empty/error/loading states, responsive layouts and dark-mode support. Apply a consistent, restrained shadcn-style component language to the existing Vue/Bootstrap application instead of replacing functional views or introducing a React runtime. Treat the brand's cyan as a highlight, not low-contrast body text. Preserve all authorization, capture, search, detail, AI and settings behavior. No fabricated data, activity or availability indicators.

The signature interaction is the scoped workspace: selecting a project visibly updates the environment and its captured channels; a selected record opens in place without losing project context. Motion is limited to short state feedback and respects reduced-motion preferences.

AI provider administration belongs under Settings. Show administrators an honest empty state, editable approved providers and models, and clear save, conflict and recovery feedback; configuration is not a connectivity test. In the inbox, explain disabled or unavailable AI and show a setup link only to administrators. The selected provider's destination and the fields to be sent remain visible before an explicit request. Provider configuration follows the shell's responsive, light/dark and Arabic/RTL conventions.
