# MIM DevLab application

Mode: operate. Build path: code-first, selected by the user.

## Direction contract

**THESIS:** Keep the active project, environment and captured record visible as one practical workspace.

**OWN-WORLD:** Use the official MIM identity as the pinned visual reference: white and metallic gray surfaces, dark purple controls, a restrained cyan accent and the existing bilingual logo.

**STORY:** A developer selects a project and environment, then finds and inspects an authorized capture without leaving its scope.

**FIRST VIEWPORT:** A white ministry header and channel navigation precede project selection at left and the selected environment and capture workspace at right; the columns stack on small screens.

**FORM:** Scoped, side-by-side project and capture workspace. The surface/operate concept seed was `2467e61d`; an ordered candidate list and a user-selected concept card were not recorded. The user explicitly chose the official MIM reference and a code-first build.

**FINISH:** unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, DESIGN.md, and every shipping raster carrying its provenance

## Direction

MIM DevLab is a secure workbench for finding and testing captured messages. Its visual identity follows the Ministry's official brand-identity page and short guide: metallic grays are the foundation, with dark purple `#413258`, bright blue `#1AD9C7`, and restrained dark pink `#BD9F9D`. Use the existing full bilingual logo on a clear light surface with appropriate breathing room; its published digital minimum is 140 pixels wide. The official website uses IBM Plex Sans for English and IBM Plex Sans Arabic for Arabic. The guide specifies Lyon and Diodrum; licensed font assets have not been provided, so the website's IBM Plex family is the practical current fallback.

## First viewport

A quiet white brand header identifies the ministry and MIM DevLab. A clear application navigation separates captured channels from shared projects and groups. The project screen keeps group and project selection in a compact left column and the selected environment, captured records and inspection in the main workspace. Primary actions and current scope are visible without promoting administrative controls above the work. At narrow widths navigation wraps or scrolls and the workspace stacks without horizontal page overflow.

## Behavior and quality

Use native, keyboard-accessible buttons, forms, disclosure elements and tabs, with visible focus, clear empty/error/loading states, responsive layouts and dark-mode support. Apply a consistent, restrained shadcn-style component language to the existing Vue/Bootstrap application instead of replacing functional views or introducing a React runtime. Treat the brand's cyan as a highlight, not low-contrast body text. Preserve all authorization, capture, search, detail, AI and settings behavior. No fabricated data, activity or availability indicators.

The signature interaction is the scoped workspace: selecting a project visibly updates the environment and its captured channels; a selected record opens in place without losing project context. Motion is limited to short state feedback and respects reduced-motion preferences.
