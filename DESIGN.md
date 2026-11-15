---
name: MIM DevLab
description: A MIM-referenced workspace for inspecting captured messaging activity.
colors:
  primary: "#006b60"
  accent: "#006b60"
  accent-soft: "#e4f4ef"
  rail: "#fff"
  rail-active: "#e4f4ef"
  cyan: "#1ad9c7"
  rail-accent: "#006b60"
  ink: "#1a1a1a"
  muted: "#5f6c67"
  border: "#dce3df"
  canvas: "#f5f7f6"
  surface: "#fff"
  dark-ink: "#e6e6e6"
  dark-muted: "#b3b3b3"
  dark-border: "#4b514f"
  dark-canvas: "#1a1a1a"
  dark-surface: "#242725"
  dark-accent: "#66d6c7"
  dark-accent-soft: "#293d39"
  dark-rail: "#141716"
  dark-intro: "#202a27"
  dark-nav-hover: "#293a36"
  dark-nav-active: "#31514b"
  dark-count: "#43605a"
  dark-input-border: "#71817c"
  dark-action-text: "#102420"
  dark-action-hover: "#a4e9df"
  dark-action-pressed: "#44c9b9"
typography:
  display:
    fontFamily: "IBM Plex Sans, system-ui, sans-serif"
    fontSize: "clamp(2.2rem, 4vw, 3.25rem)"
    lineHeight: 1.1
    letterSpacing: "-0.03em"
  headline:
    fontFamily: "IBM Plex Sans, IBM Plex Sans Arabic, sans-serif"
    fontSize: "clamp(1.75rem, 2.3vw, 2.25rem)"
    fontWeight: 600
    letterSpacing: "-0.035em"
  title:
    fontFamily: "IBM Plex Sans, IBM Plex Sans Arabic, sans-serif"
    fontSize: "1.4rem"
    fontWeight: 600
    letterSpacing: "-0.025em"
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
  control: "0.5rem"
  inset: "0.6rem"
  card: "0.85rem"
  pill: "999px"
spacing:
  compact: "0.25rem"
  project-row: "0.75rem"
  sidebar-inset: "1.3rem"
  workspace-top: "2.5rem"
components:
  product-brand:
    textColor: "{colors.ink}"
  button-primary:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.surface}"
    rounded: "{rounded.control}"
    padding: "0.375rem 0.75rem"
  button-outline-primary:
    textColor: "{colors.primary}"
    rounded: "{rounded.control}"
    padding: "0.375rem 0.75rem"
  field:
    rounded: "{rounded.control}"
    height: "2.55rem"
    padding: "0.375rem 0.75rem"
  navigation-rail:
    backgroundColor: "{colors.rail}"
    textColor: "{colors.ink}"
    typography: "{typography.navigation}"
    width: "15rem"
  workspace-card:
    backgroundColor: "{colors.surface}"
    rounded: "{rounded.card}"
    padding: "clamp(1.25rem, 2vw, 1.75rem)"
  selected-project:
    backgroundColor: "{colors.accent-soft}"
    textColor: "{colors.accent}"
    rounded: "{rounded.control}"
    padding: "{spacing.project-row}"
  channel-tabs:
    backgroundColor: "{colors.canvas}"
    rounded: "{rounded.inset}"
    padding: "{spacing.compact}"
  count:
    backgroundColor: "{colors.accent-soft}"
    textColor: "{colors.accent}"
    rounded: "{rounded.pill}"
    padding: "0.15rem 0.5rem"
---

# Design System: MIM DevLab

## Overview

**Creative North Star: "Modern MIM Workspace"**

A refined, spacious operational workspace uses a light neutral navigation rail and work area. Its product mark combines a geometric gray M and a turquoise facet on a charcoal rounded square, paired with the MIM DevLab wordmark. The palette is informed by the MIM identity; the mark is not the official Ministry emblem, and formal brand approval has not been established.

The desktop shell keeps navigation, context and working panels distinct. On smaller screens the same navigation becomes a compact horizontal row above the workspace. Project and environment context remains close to captured data. The separate sign-in screen uses the same neutral and green palette with an introductory panel and a form. These rules describe the built interface, not a claim that every screen has been audited.

**Key Characteristics:**

- Light neutral navigation and a distinctive product mark with the MIM DevLab wordmark.
- A neutral canvas, bordered surfaces and restrained cyan highlights.
- Clear hierarchy and comfortable spacing around project and capture controls.
- Responsive navigation, theme choices and direction-aware layout.

## Colors

Neutral gray surfaces give the workspace structure; turquoise and its darker accessible green counterpart provide emphasis.

### Primary

- **Deep green:** filled primary actions, links and their outline variants in light mode.
- **Soft green:** selected projects, navigation and their hover backgrounds.
- **Light rail:** the desktop rail remains distinct through its border and active state.

### Secondary

- **Cyan and light rail accent:** small identity or state highlights, including the product mark and active rail icon.

### Neutral

- **Ink and muted gray:** content and supporting text.
- **Canvas, surface and border:** workspace background and separation between controls and panels.
- **Dark palette:** charcoal and gray surfaces use a restrained turquoise accent for actions, selections and focus. The gray and turquoise reference the [archived 2021 MIM brand guide](https://new.wasmenia.com/en/brands/ministry-of-industry-and-mineral-resources/guidelines/13ed42ac-8f9b-4029-9c61-9999f91c9808); formal brand approval is not established.

The existing `--devlab-purple` and `--devlab-purple-soft` interface tokens carry the accent and selection roles; they resolve to deep green and soft green in light mode, and turquoise and dark green-gray in dark mode.

**The Accent Rule.** In light mode, use deep green for readable actions and selection, with cyan for small identity highlights. In dark mode, use turquoise for primary actions, selection and focus while keeping ordinary text neutral and readable.

## Typography

The Vue application uses IBM Plex Sans and IBM Plex Sans Arabic with a sans-serif fallback, loading weights 400, 500 and 600. IBM Plex Mono is bundled; existing message source views use a Courier-style monospace stack. Authentication pages use IBM Plex Sans with a system fallback, supplied at regular and semibold weights through two exact public font assets under the same-origin font policy.

- **Display:** the sign-in introduction uses a prominent fluid title with tight spacing and a compact line height; at widths up to `700px` it becomes `2rem`.
- **Headline:** workspace page titles use the fluid headline token and semibold weight.
- **Title:** selected project names use the title token, wrap long names, and sit above supporting copy.
- **Body and labels:** descriptions use `0.9rem` with `1.55` line height; project and environment labels use the label token. Navigation uses the navigation token.

**The Legible Scope Rule.** Keep project and environment names readable and allow long project names to wrap.

## Layout

The desktop shell uses a `15rem` rail and a flexible main area. A surface-colored top bar holds the current location and utility controls. The centered workspace is at most `100rem` wide, with `2.5rem` top padding and horizontal padding of `clamp(1.25rem, 3vw, 2.5rem)`.

Shared workspaces use Projects for searchable project cards, Inbox for captured data, and Settings for groups, projects, environments and accounts. Instance-wide mailboxes remain available to permitted users from Settings. The inbox shows the current group, project and environment in a compact path; Change reveals the labeled selectors. Project management uses a three-to-nine column split; within captured data, list and detail areas take five and seven columns. Below `992px`, project management stacks and the inbox shows either the capture list or the selected detail. Returning to the list restores focus to the selected capture. At widths up to `767px`, the rail becomes a horizontal navigation row, the channel controls fit into a compact grid, and search shares a row with its button. Standalone mode retains its channel navigation.

The selected environment offers Captured data and Integration views together. The integration view reuses the connection guide from project settings; credential administration remains in settings and the selected capture stays open when switching views within an environment. The guide groups email, HTTP and CI instructions by task, with selectable environment values and copy feedback where the browser supports clipboard access. The selected view remains active when changing projects or environments, while captures are reloaded for the new scope. Email list rows show the sender where available and limit long subjects and snippets to two lines. On desktop the capture list scrolls within a bounded area so long lists do not push the selected detail out of view.

Email details group preview, plain text, HTML source, headers, web addresses and HTML checks into one labeled view selector. The selected view occupies the same space, and a slow inspection can be left without waiting for it to finish. Raw email remains available beside the subject.

When an AI request is pending, a labeled cancel action appears beside the disabled AI actions. Its status announces cancellation, and keyboard focus returns to the AI actions. The disclosure explains that a provider may continue processing content it has already received.

Selected SMS records offer callback activity on demand. The activity view distinguishes receiver responses from SMS delivery and labels unfinished activity as potentially interrupted.

Webhook details offer a collapsed JSON value check beneath the body. Its labeled pointer and expected-value fields show match, mismatch, missing, loading and error states without displaying the captured value in the result.

The sign-in screen uses a two-column introductory panel and form within a `1100px` maximum width; it stacks at `700px` and below. In Arabic mode, the implemented shell uses logical spacing, reversed directional chevrons and isolated bidirectional names. Some settings, errors, sign-in and legacy surfaces remain English and are identified as such; do not infer full Arabic translation or RTL coverage.

**The Scope Stays Visible Rule.** Keep the selected project and environment adjacent to capture work; preserve their reading order when the columns stack.

## Elevation & Depth

Ordinary workspace cards are flat, separated by a border, surface contrast and spacing. The selected channel tab is slightly raised with `0 1px 3px rgba(26, 26, 26, 0.14)`. Focused fields add `0 0 0 0.2rem rgba(0, 132, 119, 0.16)` around a green border.

**The Quiet Surface Rule.** Use borders and surface contrast for ordinary panels; reserve the small shadow for the selected channel tab.

## Shapes

Workspace cards use gently rounded `0.85rem` corners. Fields, buttons and project rows use `0.5rem` corners, while the channel track and record detail use `0.6rem`. Counts are pills. The unselected record-detail placeholder uses a dashed border; a selected record uses a solid border. The product mark is a charcoal rounded square containing a gray geometric M and turquoise facet.

## Components

### Product mark

The workspace and authentication headers pair the product mark with the MIM DevLab wordmark. The mark is `3rem` square in the desktop workspace and `2.5rem` at widths up to `767px`; authentication uses `48px`. The same mark supplies the favicon, notification and PWA icons. The official Ministry logo asset remains in the repository, separate from this product identity.

### Buttons and fields

Primary actions use a filled green button in light mode and turquoise in dark mode; secondary project actions use outlines. In dark mode, selected checkboxes, radio buttons and switches use turquoise with dark marks, while inactive switches and slider tracks use gray. Expanded accordions and active menu items use green-gray backgrounds. Controls are rounded, and fields have a minimum height of `2.55rem`. Focused fields change border color and receive a tinted ring. A global visible-focus outline is defined, while Bootstrap buttons use their own focus shadows. Disabled Bootstrap buttons use `0.4` opacity. The sign-in form has full-width labeled fields and a full-width primary action.

### Navigation and counts

The desktop rail groups available destinations and uses a soft green surface in light mode or green-gray in dark mode for the active destination. Counts are compact pills. The mobile rail retains the visible destinations in equal-width cells, with labels below icons. The current link exposes its current-page state; the skip link appears on focus. The top bar provides language and appearance controls, with System, Light and Dark choices.

### Cards and scoped selection

Project selection, project overview and captured-data sections use bordered surface cards. The project-list inset is `1.3rem`; overview and capture card insets scale from `1.25rem` to `1.75rem`. Selected projects use soft green with semibold green text and expose a pressed state. The environment picker is labeled. Selected capture rows use a soft fill and green border, and their details occupy a labeled region.

### Channel tabs and status

Channel options sit on a rounded canvas-colored track; the selected option uses the surface color, green text and the small shadow above. The selected state is exposed through a pressed state, and keyboard focus uses a `3px` teal outline with a `2px` offset. Connection status is communicated in text as well as by an indicator. List hover transitions last `120ms` and are disabled for reduced motion.

### Sign-in

The sign-in introduction is a soft green panel in light mode and a dark neutral panel in dark mode, with a short accent rule and compact channel pills. A separate bordered form surface contains the local-account fields. The header pairs the product mark and wordmark with an appearance selector. Dark mode shares the workspace's gray and turquoise palette.

## Do's and Don'ts

### Do:

- **Do** preserve the product mark and MIM DevLab wordmark as separate, recognizable elements.
- **Do** keep keyboard focus visible and label project, environment and capture controls.
- **Do** communicate connection and selection state in text or semantics as well as color.
- **Do** maintain light, dark and system appearance choices and direction-aware spacing.

### Don't:

- **Don't** use cyan as low-contrast body text.
- **Don't** claim full Arabic translation or RTL coverage from the implemented shell alone.
- **Don't** present the visual reference as formal MIM brand approval.
- **Don't** treat the sidecar's generated tonal ramps as additional implemented product colors.
