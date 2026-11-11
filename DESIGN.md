---
name: MIM DevLab
description: A Ministry-branded workspace for inspecting captured messaging activity.
colors:
  purple: "#413258"
  cyan-accent: "#1ad9c7"
  ink: "#1a1a1a"
  muted: "#5c5c64"
  border: "#e1e1e5"
  canvas: "#f6f6f7"
  surface: "#fff"
  purple-soft: "#f5f3ff"
  focus-teal: "#0e8e9a"
  dark-ink: "#f3f3f3"
  dark-muted: "#c4c0ca"
  dark-border: "#4b4354"
  dark-canvas: "#17131c"
  dark-surface: "#241e2b"
  dark-purple: "#ede1f6"
  dark-purple-soft: "#383041"
typography:
  headline:
    fontFamily: "IBM Plex Sans, IBM Plex Sans Arabic, sans-serif"
    fontSize: "clamp(1.6rem, 2.3vw, 2rem)"
    fontWeight: 600
  title:
    fontFamily: "IBM Plex Sans, IBM Plex Sans Arabic, sans-serif"
    fontSize: "1.25rem"
    fontWeight: 600
  body:
    fontFamily: "IBM Plex Sans, IBM Plex Sans Arabic, sans-serif"
  label:
    fontFamily: "IBM Plex Sans, IBM Plex Sans Arabic, sans-serif"
    fontSize: "0.8rem"
    fontWeight: 600
  navigation:
    fontFamily: "IBM Plex Sans, IBM Plex Sans Arabic, sans-serif"
    fontSize: "0.875rem"
    fontWeight: 500
rounded:
  control: "0.45rem"
  inset: "0.55rem"
  card: "0.75rem"
  pill: "999px"
spacing:
  compact: "0.25rem"
  control-gap: "0.5rem"
  panel-inset: "1.25rem"
  workspace-top: "2rem"
components:
  button-primary:
    backgroundColor: "{colors.purple}"
    textColor: "{colors.surface}"
    rounded: "{rounded.control}"
    padding: "0.375rem 0.75rem"
  button-outline-primary:
    textColor: "{colors.purple}"
    rounded: "{rounded.control}"
    padding: "0.375rem 0.75rem"
  field:
    rounded: "{rounded.control}"
    padding: "0.375rem 0.75rem"
  main-navigation:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.muted}"
    typography: "{typography.navigation}"
  workspace-card:
    backgroundColor: "{colors.surface}"
    rounded: "{rounded.card}"
    padding: "{spacing.panel-inset}"
  selected-project:
    backgroundColor: "{colors.purple-soft}"
    textColor: "{colors.purple}"
    rounded: "{rounded.control}"
    padding: "0.7rem"
  channel-tabs:
    backgroundColor: "{colors.canvas}"
    rounded: "{rounded.inset}"
    padding: "{spacing.compact}"
  count:
    backgroundColor: "{colors.purple-soft}"
    textColor: "{colors.purple}"
    rounded: "{rounded.pill}"
    padding: "0.1rem 0.35rem"
---

# Design System: MIM DevLab

## Overview

**Creative North Star: "The Scoped MIM Workbench"**

The implemented interface is an operational workspace: white and light-gray surfaces support dense, readable controls, with purple used for decisions and selection and cyan reserved for small highlights. The existing bilingual Ministry logo anchors the header on white. This direction follows the user-pinned official MIM identity as a visual reference; it has not received formal brand approval.

Selection remains visible alongside the work it affects. The code-first implementation is the source for the rules below; the brief records no ordered concept candidates or selected concept card. The sidecar's generated tonal ramps are panel previews, not additional colors implemented by the application.

**Key Characteristics:**

- White branded header and quiet gray workspace.
- Purple controls and selected states with restrained cyan accents.
- Compact, bordered panels with clear labels and visible focus.
- Project, environment and selected capture kept in view where space permits.

## Colors

The palette is a light neutral base with a dark purple primary and a sparing cyan accent.

### Primary

- **Ministry purple:** primary action backgrounds, active text, outlines, disclosure labels, and selected project text.
- **Soft purple:** selected projects, selected or unread captures, and hover surfaces.
- **Cyan accent:** the active navigation underline and a small highlight; it is not used for body copy.
- **Focus teal:** keyboard outlines and the connected-state dot, accompanied by text.

### Neutral

- **Ink and muted gray:** primary content and secondary explanatory text.
- **Canvas and surface:** gray workspace behind white header and bordered panels.
- **Border gray:** quiet separation between panels and controls.

**The Accent Rule.** Use cyan as a small navigation or state highlight; keep primary text and actions readable in their established colors.

The application also defines dark-mode overrides for ink, muted text, borders, canvas, surfaces, purple and soft purple. The cyan accent remains unchanged. Verify individual controls and contrast in both modes when extending a view; the presence of overrides alone is not evidence that every screen has passed an accessibility audit.

## Typography

The Vue application loads IBM Plex Sans and IBM Plex Sans Arabic at weights 400, 500 and 600, with sans-serif fallback; IBM Plex Mono is also bundled. The standalone sign-in page uses its own `system-ui, sans-serif` stack. These fonts do not by themselves provide Arabic localization or right-to-left layout.

- **Page heading:** semibold and fluid, as recorded in the headline token.
- **Project heading:** semibold title size, with long names allowed to wrap.
- **Labels and navigation:** compact and moderately weighted; labels for group and environment use the label token.
- **Secondary description:** muted, at `0.9rem` in project headings.
- **Message source and plain text:** a Courier-style monospace stack at `0.85em` in the existing source views.

**The Legible Scope Rule.** Keep project and environment names readable and allow long project names to wrap.

## Layout

The application header has a brand row and a separate channel navigation row. Its brand mark is `148px` wide in the main layout and `140px` at widths up to `767px`; the logo remains on white. The workspace is centered with a maximum width of `100rem`, horizontal padding `clamp(1rem, 2.5vw, 2.25rem)`, and a `2rem` top inset.

The project workspace uses a Bootstrap large-screen grid: project selection occupies three of twelve columns and the project and capture workspace nine. The capture list and detail area use five and seven columns respectively. Below the large breakpoint (`992px`), those columns stack. At widths up to `767px` the header wraps, the environment picker becomes full width, and workspace top padding is `1.25rem`. At widths up to `575px`, navigation wraps and its icons are hidden.

The separate sign-in page uses a two-column intro and form layout which becomes one column at `700px` and below.

**The Scope Stays Visible Rule.** Keep the selected project and environment adjacent to capture work; on narrow screens preserve their reading order when the columns stack.

## Elevation & Depth

Most application cards are flat white surfaces with a one-pixel border and no shadow. Separation comes from the canvas, borders and spacing. The selected channel tab is an exception, using `0 1px 3px rgba(26, 26, 26, 0.14)` to lift it slightly from its gray track. Focused fields have a purple-tinted ring in addition to the shared visible outline.

**The Quiet Surface Rule.** Use the existing border and surface contrast for ordinary panels; the selected channel tab has a small shadow.

## Shapes

Cards use the card radius, controls and selected project rows the control radius, and the capture detail and channel-tab track the inset radius. Counts are pills. Capture details use a solid one-pixel border; the unselected detail placeholder uses a dashed border.

## Components

### Buttons and fields

Primary actions use a purple fill and white label; secondary project actions may use purple or gray outlines. Buttons and fields share gently rounded corners. Field focus changes its border and adds a tinted ring. A global `:focus-visible` rule supplies a `3px` teal outline with a `2px` offset, while Bootstrap button, field, and channel-tab selectors suppress that outline and use their own purple focus shadows. The standalone sign-in controls use the teal outline. Busy actions can be disabled; the configured button disabled opacity is `0.4`.

### Navigation and counts

The main navigation uses muted text, purple active text, and a `3px` cyan underline for the current page. Counts use a soft-purple pill. The skip link becomes visible on focus. On compact widths the navigation wraps and text remains visible.

### Cards and scoped selection

Project selection, project overview and captured data are bordered cards with `1.25rem` internal padding. A selected project has a soft-purple fill, purple text and semibold weight; its button exposes the pressed state. Environment selection is labeled. A selected capture has a soft-purple fill and purple border, with its details in a labeled region; an empty detail panel asks the user to select a record.

### Channel tabs and status

Channel options sit in a gray rounded track. The active option has a white surface, purple text and a slight shadow, and uses a pressed state. Connection status is communicated in text as well as by the small indicator. List-item background transitions run for `120ms`; the reduced-motion rule disables that transition.

## Do's and Don'ts

### Do:

- **Do** preserve the existing bilingual Ministry logo on a clear white background.
- **Do** keep keyboard focus visible and label project, environment and capture controls.
- **Do** use text alongside color for connection and selection state.
- **Do** retain the dark-mode token overrides when extending the application.

### Don't:

- **Don't** use cyan as low-contrast body text.
- **Don't** claim full Arabic or right-to-left support from font loading alone.
- **Don't** present the visual reference as formal Ministry brand approval.
- **Don't** present generated tonal ramps as implemented product colors.
