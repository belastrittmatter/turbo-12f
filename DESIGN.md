# turbo-12f Design System

**Aesthetic Direction:** **Obsidian + Plum + Electric Orchid** — dark-default technical manual & control-plane visual language built for deterministic software delivery (`Ask -> Confirm -> Run -> Release`).

---

## 1. Repository Artifacts

| Artifact | Purpose | Location |
| :--- | :--- | :--- |
| Canonical Token Spec (JSON) | W3C DTCG source of truth across all surfaces | [design/tokens/tokens.json](design/tokens/tokens.json) |
| Web / CSS Tokens | Drop-in Tailwind v4 / shadcn / Fumadocs CSS variables | [design/tokens/tokens.css](design/tokens/tokens.css) |
| TypeScript Tokens | Typed palette & signature constants | [design/tokens/tokens.ts](design/tokens/tokens.ts) |
| Go Stdlib CLI Tokens | Zero-dependency TrueColor & ANSI 256 palette constants | [design/tokens/tokens.go](design/tokens/tokens.go) |
| Mock Template Rules | Lessons from the factory UI, applied to every mock UI template | [design/mock-templates.md](design/mock-templates.md) |
| Information Design Rules | How the factory UI shows numbers, status and detail (learned from Vercel's dashboard) | [design/vercel-lessons.md](design/vercel-lessons.md) |
| Brand Vector & Icon Kit | Production SVGs, app icons, favicons | [assets/brand/final/](assets/brand/final/) |
| Hi-Res Logos & Social Cards | 2048px marks, 3840px wordmarks, 1280x640 / 2560x1280 GitHub cards | [assets/brand/final/large/](assets/brand/final/large/) |
| Desktop & Mobile Wallpapers | 4K 16:9, 3440x1440 ultrawide, 1290x2796 mobile, sculpted studio | [assets/brand/wallpapers/](assets/brand/wallpapers/) |

---

## 2. Brand Mark (`R1C2` Parallel Lanes)

- **Geometry:** Two 180°-rotationally-symmetric stepped parallelogram halves kissing at the center (`viewBox="0 0 240 120"`, `2:1` aspect ratio, `-26.565°` forward slant `dx/dy = -0.5`, outer convex corner radius ratio `0.07`).
- **Use rules:** Keep at least `25%` clearspace around the tight mark (`turbo-12f-mark-tight-*.svg`); use the zero-overlap contour when rendering outlined/stroked marks (`2px+` border weights). Never distort aspect ratio or add gradients/drop shadows to the flat mark.

---

## 3. Color Palette & WCAG Contrast

**Dark mode is the default** across docs, social cards, and wallpapers; light mode uses the same plum-tinted neutrality paired with deep `#9e219e` orchid accents. Every pair below is measured, not estimated: text and status words reach **4.5:1** on `--background`, `--card` and `--muted`; control edges, focus rings, icons and the scrollbar thumb reach **3:1** (WCAG 1.4.3 / 1.4.11). A new colour lands only with its ratio in this table.

| Token | Dark (`default`) | Light | Contrast / Role |
| :--- | :--- | :--- | :--- |
| `--background` | `#0c0c0c` | `#faf8fa` | Primary page & terminal canvas |
| `--foreground` | `#ffffff` | `#141016` | `19.6:1` (dark) / `17.8:1` (light) primary headings & labels |
| `--muted-foreground` | `#c2c2c2` | `#554a59` | `10.3:1` (dark) / `7.0:1` (light) on the darkest/lightest well; body prose & descriptions |
| `--card` | `#131014` | `#f3eef4` | Plum-tinted elevated panels, sidebar, code blocks |
| `--popover` | `#161217` | `#ffffff` | Dialogs, menus, overlays |
| `--muted` / `--secondary` | `#18131a` / `#1e1620` | `#efe9f0` / `#ede4ef` | Inset wells, inline code chips, secondary controls |
| `--border` | `rgba(84, 53, 84, 0.58)` | `#dfd3e2` | Subtle `1px` hairline between rows and sections. Decoration only: never the only edge of a control |
| `--input` | `#745b74` | `#9c79a0` | `3.1:1` (dark) / `3.1:1` (light) on every surface: the edge of inputs, selects, checkboxes and switches |
| `--scrollbar-thumb` | `#745b74` | `#9c79a0` | `3:1`+ thumb on a transparent track (overlay scrollbars show no track) |
| `--plum-rule` | `#543554` | `#b88fbc` | Signature dashed dividers & `10px` footer trim bar |
| `--primary` | `#ff96ff` | `#9e219e` | `10.3:1` on `#0c0c0c` / `6.3:1` on `#faf8fa` brand & primary CTAs |
| `--primary-foreground` | `#0c0c0c` | `#ffffff` | Ink inside `--primary` buttons & pills |
| `--info` | `#60a5fa` | `#245fe2` | `7.2:1` / `4.6:1` worst surface. Inspecting / network boundary / running info states |
| `--success` | `#4ade80` | `#147839` | `10.5:1` / `4.6:1`. Passing gates / verified merges / green checks |
| `--warning` | `#fbbf24` | `#a94e08` | `11.0:1` / `4.7:1`. Paused / need-decision / retry waits: slows work down |
| `--danger` | `#fb7185` | `#be123c` | `6.8:1` / `5.3:1`. Act now: blocked gates / verification failures / destructive actions |
| `--role-po` · `--role-lead` · `--role-dev` · `--role-qa` · `--role-ops` | `#c084fc` · `#2dd4bf` · `#fb923c` · `#a3e635` · `#818cf8` | `#9333ea` · `#0f756d` · `#ba3e0c` · `#48750e` · `#4f46e5` | Team members (Product Owner, Tech Lead, Developer, QA, DevOps), all `4.5:1`+ as text; hues kept clear of the status colours. Always beside the member's name; `ownerOf()` in `internal/ui/web/src/lib/owners.ts` maps steps and roles to them |

- **Colour is never alone.** Status is a mark plus a word; a role colour sits beside the name. Charts (`--chart-1..5`) are non-text and need `3:1` against their ground.
- **Tints and shades** come from an existing token first; a derived one is `color-mix(in oklab, var(--token), white|black N%)`, never `in oklch` with a neutral (low-chroma hues collapse to pink in Chromium) and never a hand-edited lightness channel.
- **User preferences live in `tokens.css`, not in components:** `prefers-contrast: more` raises hairlines and the plum rule to `--input` strength and the thumb to `--foreground`; `forced-colors: active` maps edges to `CanvasText` and the ring to `Highlight`.

---

## 4. Typography & Surface Hierarchy

- **Two families on every surface** (Factory Web UI `internal/ui/web/`, Docs Site `docs-site/`, marketing site `site/`), from the `geist` npm package ([Geist](https://vercel.com/geist/brands)):
  - **Geist Sans** for UI, headings, body and statements. **Noto Sans** sits behind it for scripts Geist lacks: Vietnamese, Cyrillic, Greek and Devanagari ship as unicode-range subsets; CJK, Thai, Arabic and Hebrew fall back to the system's Noto families named in the stack.
  - **Geist Mono** for code, with **Symbols Nerd Font Mono** (`design/fonts/`, MIT) for Nerd Font icons in agent output and logs (loaded only when a private-use glyph appears) and Noto Sans Mono behind it.
  - No serif face. Emphasis comes from size, weight and colour.
- **Factory Web UI:** fluid scale `text-72` down to `text-20`, squircle radii via `corner-shape: superellipse(1.333)` as a progressive enhancement over `--radius: 0.625rem` (inside `@supports`), `20px` dot `.flow-grid`.
- **Docs Site:** `68ch` calm reading column framed by `#0c0c0c` canvas and `#131014` elevated code containers.
- **Go CLI (`cmd/t12`, `internal/cli/`):** `design/tokens/tokens.go` provides matching TrueColor (`24-bit`) and ANSI `256` escape sequences (`RGBOrchid` / `ANSI256Orchid` for highlights, `RGBPlum` / `ANSI256Plum` for rules).
- **Rules:** Headings are Geist Sans (`-0.03em` tracking on `h1`); reserve monospace strictly for code, CLI commands, flags, IDs, and `tabular-nums` data tables. The footer wordmark is outlined Geist Sans 600 at `-0.035em`, stroke `rgba(255, 150, 255, 0.16)`, with the mark as a superscript after the "f".
- **Sizes in `rem`, never `px`,** so the reader's font-size setting holds. Fluid sizes are `clamp(<rem>, <rem> + <vw>, <rem>)` with the maximum at most `2.5×` the minimum (so zoom still reaches 200%); never bare `vw`. `line-height` is unitless.
- **Wrapping:** `text-wrap: balance` on headings, card titles and `<th>`; `text-wrap: pretty` on paragraphs; neither on `*` nor on a text box with a visible fill. Prose stops at `68ch`; long ids and URLs get `overflow-wrap: anywhere`.
- **No fixed height on anything holding text** (buttons, chips, tabs, cards): `min-block-size` plus padding, so `1.5` line height and `0.12em` letter spacing never clip (WCAG 1.4.12).
- **Stable fallbacks:** the element that sets a family sets `font-size-adjust: from-font` (Geist Sans and Geist Mono separately, never once on `html`), so a Noto or system fallback keeps Geist's x-height and nothing shifts when the font arrives.

---

## 5. Signature Structural Moves

1. **Plum Dashed Divider (`.turbo-plum-divider`):** `border-top: 2px dashed var(--plum-rule)` divides mastheads and page headers from content.
2. **Anchored Bottom Plum Bar:** `10px` solid `#543554` trim band at the footer / card bottom edge.
3. **Orchid Exclusivity:** Reserve `#ff96ff` / `#9e219e` exclusively for the `R1C2` mark, primary CTAs, active indicators, and interactive links—keep surrounding chrome neutral obsidian & plum.
4. **Racing motif.** The `R1C2` mark reads as a racing livery, so a few track devices carry status in the factory UI. Each has one meaning (utilities in `internal/ui/web/src/index.css`):
   - `kerb` — striped orchid edge: something needs a person now (`kerb-danger` when a failed gate needs action).
   - `racing-line` — the path already driven, ending at the current position.
   - `track-dots` — sectors not reached yet.
   - `chequered` — finished: merged or released.
   Copy stays plain language; the motif is visual only.

---

## 6. Where the Tokens Are Used

- **Factory Web UI (`internal/ui/web/`):** `src/index.css` imports [design/tokens/tokens.css](design/tokens/tokens.css) directly; dark is the default polarity (`html.dark`, light on explicit choice, `System` follows `prefers-color-scheme`). `tokens.css` owns `color-scheme` (`light` on `:root`, `dark` on `.dark`, so native controls and scrollbars follow the tokens), `accent-color` and `scrollbar-color`; `index.html` carries `<meta name="color-scheme" content="dark light">` so the first paint is already dark. Status colors use `--info` / `--success` / `--warning` / `--danger`, charts use `--chart-1..5`, and `PageHeader` carries `.turbo-plum-divider`.
- **Marketing site (`site/`):** imports the same file; dark only.
- **Docs Site (`docs-site/`):** Fumadocs `--color-fd-*` mapping of the same palette in `app/global.css`.
- Change a color in `tokens.css` (and `tokens.json` / `tokens.ts` / `tokens.go`), never in a surface's own stylesheet.

---

## 7. Interaction

- **Tooltips:** only the optics `Tooltip` (or `Tip` for one element, `TitleTip` for truncated text). Never the native `title` attribute: it has its own delay, no styling, no cursor, and keyboard and touch users never reach it. A tooltip is a short hint someone can afford to miss; anything a reader needs to act is on the page, and anything longer than a phrase is a toggletip (an `info` button that opens the same popover on click).
- **Tooltip behaviour (WCAG 1.4.13):** opens on hover *and* focus, closes on `Escape` without moving the pointer, stays open while the pointer crosses onto it, and never moves focus. Its text is the trigger's description (`aria-describedby`); when it would only repeat the trigger's `aria-label`, it adds no ARIA at all, so a screen reader does not read it twice. Icon-only buttons keep their `aria-label` and get a `Tip` with the same words.
- **One delay:** `TOOLTIP_DELAY` (150 ms) in `optics/tooltip.tsx`, set by the single `TooltipProvider` in `main.tsx`. Neighbouring tooltips open at once after the first. Never pass a per-tooltip delay.
- **Cursors live in the `@layer base` block of `src/index.css`, never in a component:** `pointer` for anything clickable and enabled, `help` for a tooltip trigger that does nothing when clicked, `not-allowed` for `:disabled` and `[aria-disabled=true]`, `progress` for a button with `aria-busy=true` (its action is pending), `wait` for a region with `aria-busy=true` (loading). Pending beats disabled. Only the special ones (`grab`, `zoom-in`, resize) are set by hand.
- **Disabled with a reason:** keep the button focusable with `focusableWhenDisabled` (or `aria-disabled`) inside a `Tip`, so the reason opens on hover and focus. A native `disabled` button never receives the pointer events.
- **Focus:** every control shows a `:focus-visible` outline (not `:focus`), solid `--ring` at `2px` with a `2px` offset: `3:1` against the page. Never `outline: none` without that replacement, never a translucent ring (`ring/50` drops to `2.4:1` in light), never a `box-shadow` alone (forced colours erase it). Inside a scrolling row, items use an inset outline (`outline-offset: -2px`) so the scroller does not clip it.
- **Targets:** at least `24×24` CSS px (WCAG 2.5.8) via `min-block-size` / `min-inline-size` or padding, never a fixed `height`; larger under `@media (pointer: coarse)`.
- **Hover reveals:** a control or detail that appears on row hover also appears on `:focus-within`, and is always visible under `@media (hover: none)`. Menus may open on hover, never only on hover.
- **Native first:** `<button>` for actions, `<a href>` for navigation; native `<dialog>` / `popover` and `<details>` before a scripted overlay; `accent-color` themes checkboxes, radios and progress before any `appearance: none` redraw. Never `user-select: none` on content.

---

## 8. Web Platform Baseline

The CSS and HTML rules come from Google's [modern-web-guidance](https://github.com/GoogleChrome/modern-web-guidance) (`npx -y modern-web-guidance@latest search "<capability>"` before building any UI pattern). Guide ids are in brackets.

- **Browser policy:** Baseline *Widely available* features are used freely. *Newly available* ones (`popover`, `light-dark()`, `scrollbar-color`, container style queries, scroll-driven animations, `font-size-adjust`) ship only as progressive enhancement behind `@supports` or a feature check, with the page still complete without them; no unconditional polyfill.
- **Cascade:** layers, not specificity games (`@layer base` for element defaults, utilities above it); `:where()` for overridable defaults; `:not()` to exclude rather than undo (`button:hover:not(:disabled)`); `@scope` when the nearest theme should win. No global resets on `*`. Logical properties (`margin-inline-start`, `inset-block-start`) where the layout should flip in RTL. [`css`]
- **Tokens:** no literal colour, size or duration in a component; tier the names (palette → semantic `--danger` → component) only as deep as the use needs. [`css`]
- **Dark mode:** class-driven tokens with `color-scheme` set beside them; the theme setting has three states (System, Light, Dark), stores only an explicit choice, and an inline script in `<head>` applies it before first paint. [`dark-mode`, `dark-mode-toggle`]
- **Layout:** components respond to their container (`@container`), pages to `#main`'s container (`@3xl/main:`…); `dvh` not `vh` for full-height panes; `aspect-ratio` or `width`/`height` on every image and chart so nothing shifts. [`responsive-design`, `css-layout`]
- **Tables:** real `<table>` with `<th scope>`, a sticky header, numbers right-aligned in `tabular-nums`; narrow containers stack rows with labels from `data-label`; a scrolling table wrapper is `role="region"`, labelled and `tabindex="0"`. Long cells truncate with an ellipsis and reveal on hover and focus, never through `title`. [`responsive-table`, `single-line-overflow`]
- **Scrolling:** default scrollbar width (`thin` is too small a target); horizontal rows of chips and tabs fade at the edge only when there is more to scroll (`scroll-fade-x`). [`browser-ui-theming`, `scrollability-affordance-hints`]
- **Motion:** animate `transform` and `opacity` only; enter and exit with `@starting-style` and `transition-behavior: allow-discrete`. Reduced motion is decided per animation, next to it: spatial motion goes inside `@media (prefers-reduced-motion: no-preference)`, a spinner slows down under `reduce`; colour transitions stay. Never a global `animation-duration: 0.01ms`. Only states that are still moving animate, and a running mark ends in a still final state, never at `opacity: 0`. [`motion`]
- **Forced colours:** the racing cues (`kerb`, `chequered`, `track-dots`, `racing-line`) are gradients and vanish in forced colours, so each sits beside a word or icon that carries the same meaning, and the `kerb` edge keeps a `border` fallback. [`color`]
- **Noise:** no modal the reader did not ask for; a blocking dialog only for a consequential action (delete, pay, ship); secondary detail behind a popover, `<details>` or a link. [`content-first-noise-reduction`]
