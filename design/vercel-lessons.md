# Information design learned from Vercel's dashboard

Rules the factory UI follows, taken from Vercel's dashboard screenshots in its docs and changelog and from the Geist
design-system pages (2026-12-01). They are about how information is shown, not about Vercel's look.

1. **Card title: one or two nouns.** No sentence, no verb. A muted count or time range may sit beside it ("Parts
   4/10 merged"). A chevron on the right opens the page with the detail; no "View details" link.
2. **Big number, small label.** The value is large and semibold, the label small and muted above it, a muted line
   under it for context ("96 sessions", "of about $71.62"). Never put a number inside a sentence.
3. **Measure tabs.** A row of equal cells edge to edge, split by hairlines (`MetricRow`, `MetricCell`). Picking a
   cell underlines it and switches what is shown under it (the Timeline splits the measure by team member).
4. **Ranked lists use a bar behind the row.** Label left, value right, a faint bar whose width is the share.
5. **Status is a dot and a word.** A tinted pill only for something that needs attention. Only states that are still
   moving animate.
6. **Empty state: one icon and one line**, positive when it can be ("Nothing is blocking."). No empty table.
7. **Tooltips explain why or the limit, not the label**, open on hover and focus after one shared delay (150 ms),
   and sit on a help cursor. Clickable things show a pointer, disabled ones not-allowed.
8. **Show, don't tell.** No paragraph explaining a chart; the legend, the colour and the label carry it. An info
   button is for the rare number that needs a sentence.
9. **Secondary detail waits for hover or click.** Keep at most two visible controls per row.
10. **Numbers right-aligned in tables with tabular figures; unknown is "–".** Ids and paths in mono.
