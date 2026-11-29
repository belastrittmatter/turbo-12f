---
name: pick-ui-library
description: Pick the library for a frontend task from the curated list the starter ships: primitives, toasts, drawers, command menus, OTP, numbers, motion, charts, state, styling.
---

> **Factory note (adapted for the Engineer).** SOURCE: the `pick-ui-library` skill of https://github.com/emilkowalski/skills (`skills/pick-ui-library/SKILL.md`, commit 64eb3deb9a5f), sha256 db10dc6b2a0c340d873f69e35140ceb3c929e15664b33fcacd1ecb25c5574df3. You work with no network: every library below is already in the project's `package.json`, and you install nothing. A task the list does not cover is built from what is installed, never from a new package.

## How to use this

1. Identify the task, not the widget someone named. "Show a dropdown" is a primitives task.
2. Use the project's Optics component for it when one exists (`src/client/components/optics/`): it already wraps the right library in the project's style.
3. Otherwise use the library from the list directly, styled with the theme's Tailwind classes.
4. Use one library per task; do not build by hand what the list covers.

## The list (all installed)

| Task | Use |
| --- | --- |
| Dialogs, popovers, menus, selects, tabs, switches and other accessible primitives | Optics `dialog` when available; otherwise `@base-ui/react` directly styled with Tailwind theme classes |
| Command menu (⌘K) | Optics `command` (cmdk) |
| Toasts and notifications | Optics `sonner` (Sonner) |
| Drawers and bottom sheets, mobile menus | Optics `drawer` (vaul-base, Vaul on Base UI) |
| One-time codes | `input-otp` directly, styled with Tailwind theme classes |
| Animating numbers (counts, prices, stats) | `@number-flow/react` |
| Springs, layout, enter and exit animation | `motion` |
| Subtle fades, text reveals, and grid backgrounds | `src/client/components/effects/` (`blur-fade`, `grid-pattern`, `text-animate`; see its SOURCES.md) |
| Charts | `recharts` directly |
| Dates and calendars | `react-day-picker` and `date-fns` directly |
| Tables with sorting and paging | `@tanstack/react-table` directly |
| Conditional class names | `cn` (clsx and tailwind-merge) |
| Components with real variants (size, intent, state) | `cva` (class-variance-authority) |

A simple hover or fade needs no library: a Tailwind transition is the right tool. Reach for `motion` only for springs, layout or exit animation, and keep it under 300 ms and behind `prefers-reduced-motion`.

## Common mismatches to catch

- A toast built by hand or with a dialog: use Sonner.
- A `div` dropdown or dialog with hand-made focus handling: use the Optics component.
- A number animated by re-rendering text: use NumberFlow.
- A mobile menu as a full-page overlay: use the drawer.
- Template-literal class ternaries three conditions deep: `cn`, or `cva` when it is variant-shaped.
