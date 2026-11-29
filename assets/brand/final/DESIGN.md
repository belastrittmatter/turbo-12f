# turbo-12f Visual Design System

**Aesthetic Direction:** Obsidian + Plum + Electric Orchid — high-contrast technical manual & control-plane aesthetic built for dark-default reading and operational clarity.

---

## 1. Brand Mark (`R1C2` Parallel Lanes)

- **Symbol:** Two 180°-rotationally-symmetric stepped L-halves kissing cleanly at the center (`viewBox="0 0 240 120"`, `2:1` aspect ratio, `-26.565°` forward slant).
- **Production Assets:** [assets/brand/final/](./)
  - Square mark (`128x128` SVG / `512x512` PNG): `turbo-12f-mark-dark.*`, `turbo-12f-mark-light.*`
  - Inline UI mark (`240x120` SVG): `turbo-12f-mark-tight-dark.svg`, `turbo-12f-mark-tight-light.svg`
  - Wordmarks (`640x160` SVG / `1280x320` PNG): `turbo-12f-wordmark-dark.*`, `turbo-12f-wordmark-light.*`
  - App icons & favicons: `turbo-12f-icon-{dark,light}.{svg,png}`, `favicon.svg`, `favicon-32.png`, `apple-touch-icon.png`

---

## 2. Color System & Contrast

Dark mode (`#0C0C0C`) is the default experience. Light mode (`#FAF8FA`) preserves the same plum neutrality with a deeper orchid primary (`#9E219E`) to maintain WCAG AA+ contrast.

| Role | Dark Mode | Light Mode | Usage |
| :--- | :--- | :--- | :--- |
| Canvas (`--background`) | `#0C0C0C` | `#FAF8FA` | Primary page background |
| Elevated Card (`--card`) | `#131014` | `#F3EEF4` | Code blocks, cards, sidebar |
| Popover (`--popover`) | `#161217` | `#FFFFFF` | Dialogs, menus, overlays |
| Primary Ink (`--foreground`) | `#FFFFFF` | `#141016` | Headings, active labels, emphasis |
| Secondary Ink (`--muted-foreground`) | `#C2C2C2` | `#554A59` | Body prose, metadata, descriptions |
| Structural Plum (`--plum-rule` / `--border`) | `#543554` / `rgba(84,53,84,0.58)` | `#B88FBC` / `#DFD3E2` | Dashed dividers, panel borders, footer band |
| Brand Accent (`--primary`) | `#FF96FF` (`10.6:1` on `#0C0C0C`) | `#9E219E` (`6.7:1` on `#FAF8FA`) | `TurboMark` lockup, primary CTAs, links, active ring |
| Ink on Accent (`--primary-foreground`) | `#0C0C0C` | `#FFFFFF` | Text inside `#FF96FF` / `#9E219E` pills & buttons |

---

## 3. Typography

- **Primary UI & Display:** Neo-grotesque sans (`Geist` in `docs-site`, `Roboto Flex Variable` in `internal/ui/web`), crisp `font-semibold` (`600`), tight display tracking (`-0.03em` on `h1`, `-0.02em` on `h2`/`h3`). Avoid serif display headings across chrome.
- **Monospace:** `Geist Mono` strictly for commands, CLI flags, code blocks, short section headers, and `tabular-nums` data tables.

---

## 4. Signature Structural Moves

1. **Plum Dashed Divider (`.turbo-plum-divider`):** `border-top: 2px dashed var(--plum-rule)` separates mastheads and doc headers cleanly from the reading body.
2. **Solid Bottom Trim Band:** `h-2.5 w-full bg-[#543554]` anchors the bottom edge of major dark surfaces (`DocsFooter`).
3. **Orchid Focus Only on Action & Identity:** Reserve `#FF96FF` / `#9E219E` strictly for brand marks, primary buttons, active nav states, and interactive links—keep reading surfaces neutral `#0C0C0C` / `#131014`.

---

## 5. Adopting in the Factory UI (`internal/ui/web/`)

1. Import `tokens.css` (or merge `:root` + `.dark` blocks into `internal/ui/web/src/index.css`) right after `@theme inline`.
2. Every shadcn/Tailwind token (`--background`, `--card`, `--primary`, `--sidebar*`, `--chart-1..5`, `--danger`, `--border`, `--ring`) and browser surface rule (`::selection`, `caret-color`, scrollbars) maps 1:1.
3. Optional: add `.turbo-plum-divider` to top-level view headers matching `docs-site`.
