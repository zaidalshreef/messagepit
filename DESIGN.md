---
name: MIM DevLab
description: Dense Operate-mode messaging lab UI — shadcn-vue craft on the official MIM brand identity.
colors:
  # Official MIM identity (mim.gov.sa/en/media-center/brand-identity), verified 28 Nov 2026.
  # Primary = MIM grays ("Natural Black" scale); distinctive = Bright Blue + Dark Purple; subtle = Dark Pink.
  mim-darkest-gray: "#111827"
  mim-dark-gray: "#666666"
  mim-medium-gray: "#b3b3b3"
  mim-light-gray: "#e6e6e6"
  mim-bright-blue: "#1ad9c7"
  mim-dark-purple: "#413258"
  mim-dark-pink: "#bd9f9d"
  # Dark theme
  background: "#111827"
  foreground: "#f9fafb"
  card: "#111827"
  popover: "#1f2937"
  muted: "#1f2937"
  muted-foreground: "#9ca3af"
  border: "#1f2937"
  input: "#374151"
  rail: "#0c111b"
  primary: "#1ad9c7"
  primary-foreground: "#111827"
  ring: "#1ad9c7"
  # Light theme
  light-background: "#f9fafb"
  light-foreground: "#111827"
  light-card: "#ffffff"
  light-muted: "#f3f4f6"
  light-muted-foreground: "#4b5563"
  light-border: "#e5e7eb"
  light-primary: "#0f766e" # Bright Blue hue, darkened for 5.47:1 text contrast on white
typography:
  sans: "IBM Plex Sans, IBM Plex Sans Arabic, ui-sans-serif, system-ui"
  mono: "IBM Plex Mono, ui-monospace, monospace"
radius: "0.5rem"
density: dense
motion: "transform/opacity/color/shadow only; 120–260ms ease-out; reduced-motion kill switch"
depth: "flat at rest; hover lift; v-tilt 3D (≤3°) on interactive cards only; never WebGL"
---

# DESIGN.md — MIM DevLab

## Mode

**Operate** — developers live in Email / SMS / Webhooks / Settings for hours. Quiet chrome, high density, color only for meaning.

## Brand (official MIM identity)

Source: Ministry of Industry and Mineral Resources brand identity page. Grays inspired by metallic materials are the primary palette; **Bright Blue `#1ad9c7`** and **Dark Purple `#413258`** are the distinctive colors; **Dark Pink `#bd9f9d`** is a subtle secondary representing people.

- Neutrals use the MIM Natural Black scale (`#111827` → `#f9fafb`). Never zinc, slate or warm grays.
- One accent: Bright Blue. Light mode uses `#0f766e` (same hue) wherever text must reach 4.5:1.
- Dark Purple only for rare brand moments (AI mark tint, About). Dark Pink only for people (avatars).
- No green, indigo or violet; no gradients except the faint Bright Blue glare/thread wash.
- The product mark (`server/ui/favicon.svg`) is an original DevLab mark in MIM colors — not the ministry emblem. Formal brand approval is not claimed.
- Typeface: IBM Plex Sans + IBM Plex Sans Arabic (the Saudi DGA Platforms Code typeface).

## Components

shadcn-vue primitives in `server/ui-src/components/ui/` (Button, Input, Textarea, Label, Badge, Card, Tabs, Tooltip, Dialog, Sheet, DropdownMenu, Switch, ToggleGroup, Alert, Table, Avatar, Kbd, NativeSelect, Empty). Bootstrap markup is being retired surface by surface; do not add new Bootstrap classes.

## Layout & spacing

4px grid. Cards `p-4`/`p-5`, stacks `gap-3`/`gap-4`, fields `grid gap-1.5` (Label · control · help). Body `text-sm`, help `text-xs text-muted-foreground`, section titles `text-sm font-semibold tracking-tight`.

## Capture workspace

- List rows: scan-only (subject / sender → recipient / snippet / time). No IDs or actions on rows; unread = dot + weight.
- Reader: frosted toolbar (icon actions with tooltips) → header (avatar, subject or parties, time, tags, verification-code chip) → underline tabs → panels. Tools live in tabs (Headers, Checks, Activity/Delivery, Details, AI), never stacked disclosures.
- SMS renders as a chat bubble (outbound on the end side, Bright Blue tint) with a character count.
- Simulations open in a Dialog, not inline above the list.

## Motion

1. Never animate high-frequency actions (typing, list selection, keyboard).
2. Enter: opacity + 6px rise, 260ms ease-out (`mp-enter`); collections stagger 28ms/item, capped (`mp-stagger` + `--mp-i`).
3. Tabs/dialogs: fade/zoom-95 150–200ms (tw-animate-css).
4. Press: `scale(0.97)` on buttons. Everything collapses under `prefers-reduced-motion`.

## Depth

- Surfaces flat at rest (`mp-card`); interactive cards lift 2px with a stronger shadow (`mp-card-interactive`).
- `v-tilt` adds ≤3° perspective tilt plus a Bright Blue glare on fine pointers only — empty states and navigation cards, never dense lists or forms.
- Chrome (toolbars, topbar) uses blur + bevel highlight; the email preview is a white "paper" on a muted stage.

## Anti-patterns (banned)

- Purple/indigo gradients, glow spam, decorative WebGL
- Card grids for non-interactive content
- `transition: all`, missing `prefers-reduced-motion`
- Competing accents, hardcoded hex in templates
