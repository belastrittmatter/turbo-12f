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

**Dark mode is the default** across docs, social cards, and wallpapers; light mode uses the same plum-tinted neutrality paired with deep `#9e219e` orchid accents so contrast never drops below WCAG AA+.

| Token | Dark (`default`) | Light | Contrast / Role |
| :--- | :--- | :--- | :--- |
| `--background` | `#0c0c0c` | `#faf8fa` | Primary page & terminal canvas |
| `--foreground` | `#ffffff` | `#141016` | `19.6:1` (dark) / `18.1:1` (light) primary headings & labels |
| `--muted-foreground` | `#c2c2c2` | `#554a59` | `11.1:1` (dark) / `7.9:1` (light) body prose & descriptions |
| `--card` | `#131014` | `#f3eef4` | Plum-tinted elevated panels, sidebar, code blocks |
| `--popover` | `#161217` | `#ffffff` | Dialogs, menus, overlays |
| `--muted` / `--secondary` | `#18131a` / `#1e1620` | `#efe9f0` / `#ede4ef` | Inset wells, inline code chips, secondary controls |
| `--border` | `rgba(84, 53, 84, 0.58)` | `#dfd3e2` | Subtle `1px` hairline frames |
| `--plum-rule` | `#543554` | `#b88fbc` | Signature dashed dividers & `10px` footer trim bar |
| `--primary` | `#ff96ff` | `#9e219e` | `10.6:1` on `#0c0c0c` / `6.7:1` on `#faf8fa` brand & primary CTAs |
| `--primary-foreground` | `#0c0c0c` | `#ffffff` | Ink inside `--primary` buttons & pills |
| `--info` | `#60a5fa` | `#2563eb` | Inspecting / network boundary / running info states |
| `--success` | `#4ade80` | `#15803d` | Passing gates / verified merges / green checks |
| `--warning` | `#fbbf24` | `#b45309` | Paused / need-decision / retry waits |
| `--danger` | `#fb7185` | `#be123c` | Blocked gates / verification failures / destructive actions |
| `--role-po` · `--role-lead` · `--role-dev` · `--role-qa` · `--role-ops` | `#c084fc` · `#2dd4bf` · `#fb923c` · `#a3e635` · `#818cf8` | `#9333ea` · `#0f766e` · `#c2410c` · `#4d7c0f` · `#4f46e5` | Team members (Product Owner, Tech Lead, Developer, QA, DevOps), hues kept clear of the status colours. Always beside the member's name; `ownerOf()` in `internal/ui/web/src/lib/owners.ts` maps steps and roles to them |

---

## 4. Typography & Surface Hierarchy

- **Two families on every surface** (Factory Web UI `internal/ui/web/`, Docs Site `docs-site/`, marketing site `site/`), from the `geist` npm package ([Geist](https://vercel.com/geist/brands)):
  - **Geist Sans** for UI, headings, body and statements. **Noto Sans** sits behind it for scripts Geist lacks: Vietnamese, Cyrillic, Greek and Devanagari ship as unicode-range subsets; CJK, Thai, Arabic and Hebrew fall back to the system's Noto families named in the stack.
  - **Geist Mono** for code, with **Symbols Nerd Font Mono** (`design/fonts/`, MIT) for Nerd Font icons in agent output and logs (loaded only when a private-use glyph appears) and Noto Sans Mono behind it.
  - No serif face. Emphasis comes from size, weight and colour.
- **Factory Web UI:** fluid scale `text-72` down to `text-20`, squircle radii via `corner-shape: superellipse(1.333)` (`--radius: 0.625rem`), `20px` dot `.flow-grid`.
- **Docs Site:** `68ch` calm reading column framed by `#0c0c0c` canvas and `#131014` elevated code containers.
- **Go CLI (`cmd/t12`, `internal/cli/`):** `design/tokens/tokens.go` provides matching TrueColor (`24-bit`) and ANSI `256` escape sequences (`RGBOrchid` / `ANSI256Orchid` for highlights, `RGBPlum` / `ANSI256Plum` for rules).
- **Rules:** Headings are Geist Sans (`-0.03em` tracking on `h1`); reserve monospace strictly for code, CLI commands, flags, IDs, and `tabular-nums` data tables. The footer wordmark is outlined Geist Sans 600 at `-0.035em`, stroke `rgba(255, 150, 255, 0.16)`, with the mark as a superscript after the "f".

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

- **Factory Web UI (`internal/ui/web/`):** `src/index.css` imports [design/tokens/tokens.css](design/tokens/tokens.css) directly; dark is the default polarity (`html.dark`, light on explicit choice). Status colors use `--info` / `--success` / `--warning` / `--danger`, charts use `--chart-1..5`, and `PageHeader` carries `.turbo-plum-divider`.
- **Marketing site (`site/`):** imports the same file; dark only.
- **Docs Site (`docs-site/`):** Fumadocs `--color-fd-*` mapping of the same palette in `app/global.css`.
- Change a color in `tokens.css` (and `tokens.json` / `tokens.ts` / `tokens.go`), never in a surface's own stylesheet.

---

## 7. Interaction

- **Tooltips:** only the optics `Tooltip` (or `Tip` for one element, `TitleTip` for truncated text). Never the native `title` attribute: it has its own delay, no styling and no cursor. Icon-only buttons keep their `aria-label` and get a `Tip` with the same words.
- **One delay:** `TOOLTIP_DELAY` (150 ms) in `optics/tooltip.tsx`, set by the single `TooltipProvider` in `main.tsx`. Neighbouring tooltips open at once after the first. Never pass a per-tooltip delay.
- **Cursors live in the `@layer base` block of `src/index.css`, never in a component:** `pointer` for anything clickable and enabled, `help` for a tooltip trigger that does nothing when clicked, `not-allowed` for `:disabled` and `[aria-disabled=true]`, `progress` for a button with `aria-busy=true` (its action is pending), `wait` for a region with `aria-busy=true` (loading). Pending beats disabled. Only the special ones (`grab`, `zoom-in`, resize) are set by hand.
- **Disabled with a reason:** keep the button focusable with `focusableWhenDisabled` (or `aria-disabled`) inside a `Tip`, so the reason opens on hover and focus. A native `disabled` button never receives the pointer events.
