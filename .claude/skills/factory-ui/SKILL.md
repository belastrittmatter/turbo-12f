---
name: factory-ui
description: Use when changing the factory web UI (internal/ui/web): a page, tile, chart, status, tooltip, colour or copy, a redesign, or when asked to screenshot or check the UI.
---

# Factory web UI

React 19 + Tailwind v4 + Base UI "optics" components (`src/components/optics`), bun and `vp` (Vite+). Not Next.js.
The visual rules live in `DESIGN.md` (tokens, racing cues, §7 Interaction) and the information-design rules in
`design/vercel-lessons.md`. Read both before a redesign; this skill is how to apply them.

## Steps

1. **See it first.** Screenshot the surface as it is today, every tile on its own (recipe under Verify). Name each
   complaint against a tile before touching code.
2. **Find the single source.** Every concept below has one home. Extend that home; a second palette, label map,
   status icon or tooltip wrapper is the bug this skill exists to prevent.
3. **Design by subtraction.** For each tile ask: does another tile already say this? Fold it in (requirements went
   into Release, spend into the Timeline, parts into Progress). A tile earns its place with a number or a decision
   nobody else shows.
4. **Edit, then check once.** `bun run typecheck`, then `bunx vp test run <the tests of every file you touched>`
   from `internal/ui/web`. Update assertions on renamed titles and copy in the same pass.
5. **Prove it on screen** with the Verify recipe, on a conversation that has real lanes. Done = every tile you
   changed screenshotted and looked at, cursors checked on one tooltip trigger, one button and one disabled control.

## Single sources

| Concept | Home | Use |
|---|---|---|
| Team member and colour of a step or role | `src/lib/owners.ts` | `ownerOf(stepOrRoleOrName)` → `name`, `bg`, `text`, `fill`, `border`. Classic checks belong to QA, ship steps to DevOps, so one colour means one person in both flows. Colours are `--role-*` in `design/tokens/tokens.css`. A step's colour is a thin `border`, never a thick stripe. |
| Step label, icon, one-line description | `src/lib/steps.ts` | `stepInfo(id)`, `stepLabel(id)`; `StepLabel`/`StepHead` in `step-name.tsx`. The tooltip is the description only. |
| Step state icon | `src/components/status.tsx` | `CellIcon` (done, running, sent back, stopped, not reached); `RunningMark` is the one running look, used by Progress and every grid. Part states: `StateChip`, `stateInfo`. |
| Card | `Tile` in `src/components/ui-kit.tsx` | `title` 1-2 nouns, `meta` for a muted count, `to` for the chevron link. `info` only for a number that needs a sentence. |
| Row of big numbers | `MetricRow` + `MetricCell` in `ui-kit.tsx` | Tabs with `onSelect`, links with `to`, plain with `tip`. |
| Tooltip | `Tip` / `Tooltip` in `optics/tooltip.tsx` | One provider at the root, `TOOLTIP_DELAY` (150 ms). A hand-drawn tooltip (the Gantt) waits the same delay and marks its trigger `data-slot="tooltip-trigger"`. Native `title=` only on iframes. |
| Cursor | `@layer base` in `src/index.css` | pointer, help, not-allowed, progress, wait are derived from the element. Components set only grab, zoom-in and resize. A disabled button with a reason uses `focusableWhenDisabled` so its tooltip still opens. |
| Page width | `@container/main` on `#main` in `app-shell.tsx` | Page grids use `@3xl/main:`…`@5xl/main:`, not `md:`/`lg:`/`xl:`: the sidebar takes 16rem, so the window is not the page. Viewport breakpoints stay for the shell, dialogs and auth pages. A bare `grid` gets one `minmax(0,1fr)` track from `@layer base`, so a wide child can't widen the page. A table with long cells stacks its rows below `@2xl/main` (`@max-2xl/main:` + `data-label`, as in `team-metrics.tsx`); a row of chips or tabs is `Chips`: one row that scrolls (`scroll-fade-x`), never wrapped. Check every page at 390 with Detailed on. |
| Racing cues | `kerb`, `kerb-danger`, `racing-line`, `track-dots`, `chequered` in `index.css` | One meaning each (`DESIGN.md` §5). The chequered tile is the goal: merged. |

## Copy and colour

- Red is for act-now only (a blocker, a stopped step). Something that slows work down is amber; history is muted.
- Status is a dot or icon plus one word. Labels are nouns; a number never sits inside a sentence.
- Say "project", plain words, no fake data. Write for a capable reader: one line, or none when the picture says it.
- Every new colour, size or token goes into `design/tokens/` (css, json, ts) and `DESIGN.md`, never one component.

## Verify

Local, against the current server code (the dev server proxies `/api` to `T12_API`):

```sh
.claude/skills/factory-ui/scripts/dev.sh   # builds t12-ui + t12, serves the local test DB on :8796, vite on :5198
```

Sign in at `http://127.0.0.1:5198/signin` as `shots@example.com` / `shots-pass-8820`; a conversation with lanes is
`r-20261125-212436-7ecd` (classic flow). Then screenshot each tile with the eval `browser`:

```js
// every top-level tile of the page, one PNG each
const kids = await tab.evaluate(() => [...document.querySelector("main").querySelectorAll("section,[data-slot=card]")]
  .filter(e => e.getBoundingClientRect().height > 60 && !e.parentElement.closest("section,[data-slot=card]"))
  .map((e, i) => (e.setAttribute("data-shot", i), e.querySelector("h2,h3")?.textContent)))
for (const i of kids.keys()) {
  await tab.evaluate(i => document.querySelector(`[data-shot="${i}"]`).scrollIntoView({ block: "start" }), i)
  await tab.screenshot({ selector: `[data-shot="${i}"]`, path: `/tmp/tile-${i}.png` })
}
// cursors: getComputedStyle(el).cursor on a [data-slot=tooltip-trigger], a button, a :disabled control
```

Gotchas, each one cost a round:

- **Production API is older than your web code** until you deploy. Proxying the dev server to production renders new
  components against old JSON and crashes ("reading 'length'"). Look at production only after deploying both.
- **Vite HMR goes stale** after many edits ("does not provide an export named"): restart the dev server.
- **A tall tile screenshots badly** past the viewport; take a viewport shot after `scrollIntoView` instead.
- **Edit with the edit tool, not sed or scripts**: unrecorded edits make `commit.draft` leave lines behind and the
  committed tree stops building. Before pushing, check the committed tree alone: `git worktree add /tmp/t12-head HEAD`,
  link `node_modules`, `bun run typecheck`, `go build ./...`.
- `bun run build` deletes `internal/ui/web/dist/.gitkeep`: restore it, never commit the deletion.

## Deploy and look

Push `staging`, fast-forward `main`, then deploy (the server migrates the schema itself on start):

```sh
git worktree add /tmp/t12-main origin/main && mkdir -p /tmp/t12-main/.vercel && cp .vercel/project.json /tmp/t12-main/.vercel/
(cd /tmp/t12-main && vercel deploy --prod --scope cone-labs --yes); git worktree remove --force /tmp/t12-main
```

Then sign in on `https://app.cone-orgs.ggff.net` and run the same tile screenshots on the conversation in question.
