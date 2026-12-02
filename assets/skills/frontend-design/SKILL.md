---
name: frontend-design
description: Build screens that look designed, not bare or generated. Use for any change that adds or edits a page, a form or its styles.
---

> **Factory note (adapted for the Engineer).** SOURCE: the `frontend-design` skill, sha256 d91970639e9f5c37682ac7ab60094d35f1c7c1f38d731bd56396563aee10c1d3. The person already chose the look: it is the brief's **Look** section, and it wins over your taste. The starter is a React app built from the Optics design system (Base UI) and Tailwind CSS; you extend it, you never replace it or work around it. QC takes a screen shot of every screen the spec names at 375, 768 and 1280 px wide, and a screen with no stylesheet, or one wider than a 375 px phone, is a finding. Which library serves which task: the `pick-ui-library` skill.

## The design system you start from

- `src/client/index.css` holds the theme: CSS variables on `:root` and `.dark` (`--background`, `--foreground`, `--primary`, `--secondary`, `--muted`, `--accent`, `--destructive`, `--border`, `--input`, `--ring`, their `-foreground` pairs, `--radius`) and the three font families. Tailwind maps them to classes: `bg-background`, `text-foreground`, `text-muted-foreground`, `border-border`, `font-sans`, `font-serif`, `font-mono`.
- Fonts: text and headings (`h1` to `h3`) in `font-sans` (default Geist Sans, with Noto Sans next in the stack for other languages), dates, numbers and code in `font-mono` (default Geist Mono, with Symbols Nerd Font Mono for icon glyphs). `font-serif` (Geist Serif, not loaded by default) and `font-script` (Dancing Script, not loaded by default) are for a look that asks for a serif heading or a script highlight or logo. `src/client/fonts.ts` imports the active fonts and lists the optional ones with the line that loads each; to follow the person's fonts, change the import there and the family name in `index.css`. Only the fonts installed in `package.json` (`@fontsource…`) and the Geist Serif file in `src/client/fonts/` exist.
- Design sources: a custom look can be drawn from the Optics design system (the components in `src/client/components/optics`), the turbo-12f design system (https://design.turbo-12f.ggff.net), Vercel's Geist design system (https://vercel.com/geist) or shadcn/ui components (https://ui.shadcn.com). Take colors, radius, spacing, type scale and component shapes from the one the brief names, or the one closest to it, and put them in `index.css` and the Optics components. Mix at most two, so the page keeps one look.
- `src/client/components/optics/` holds the kept Optics starter components (`badge`, `button`, `card`, `command`, `dialog`, `drawer`, `empty`, `kbd`, `scroll-area`, `skeleton`, `sonner`, `spinner`), typed `.tsx` from the huyhuyhuy8s/optics fork. Import them from there, and build any additional forms, tables, or overlays directly on `@base-ui/react` and the installed UI packages; icons come from `lucide-react`. Read a component's props in its file before you use it.
- `src/client/components/effects/` holds three crafted Magic UI effects (`blur-fade`, `grid-pattern`, `text-animate`); `SOURCES.md` there says what each is. Use at most one or two per page, where the look asks for motion.
- `src/client/components/layout/SiteLayout.tsx` is the header (with the ⌘K command menu and, on phones, the drawer menu), the main area and the footer every page sits in.
- A page is a component in `src/client/pages/`, routed in `src/client/App.tsx`. Add its path to `src/shared/routes.ts` too: the server answers 404 for any path not listed there, and the command menu lists it.
- Data comes from the Hono API in `src/worker/index.ts` under `/api/...`; the page fetches it and shows a skeleton while it loads.
- There is no network: you cannot install a package or pull a component from a registry. Build anything missing from the installed components and libraries, in the Optics style.

## How to build a screen

1. Read the brief's Look and the page it names. Turn the look into the theme first: colors, radius, base font size and fonts change in `index.css` and `fonts.ts`, never inside components. No hex value or arbitrary size (`text-[13px]`, `bg-[#...]`) in a component.
2. Compose the page from Optics components and Tailwind's layout classes (`grid`, `flex`, `gap-*`, responsive `sm:`/`md:`/`lg:`). Keep each component's own variants rather than restyling it.
3. One clear hierarchy per page: one `h1`, headings in order, the main action as the default button, secondary actions quieter.
4. Every list has an empty state that says what to do next; every form shows its errors next to the field in plain words; every action names what happens ("Save post", not "Submit"); a finished action shows a toast; a changing number uses NumberFlow.
5. Build for a 375 px phone first: nothing wider than the screen, tap targets at least 40 px high, the drawer for menus. Then let the grid open up on wider screens.
6. Keep the quality floor: visible keyboard focus, a label tied to every input, contrast at WCAG AA in both themes, motion short and off under `prefers-reduced-motion`.

## Testing a screen

Test a component through what a person sees: render it with `@testing-library/react` in `test/ui/*.test.tsx` and query by role and text (`getByRole('button', { name: 'Save post' })`). Test the API in `test/worker/*.test.ts` with `app.request`.

## Restraint

Spend boldness in one place the look asks for and keep everything around it quiet. Avoid the defaults that make a page look generated: an indigo or purple accent nobody asked for, the same card and shadow on everything, gradient washes as decoration, an all-caps label over every heading, an arrow appended to every link, an effect on every section. Words are design too: plain verbs, sentence case, the project's own words from the glossary.

## Before you finish

Run the scenarios in the browser when the brief maps any to it, and look at the page at 375 and 1280 px, light and dark, if you can take a shot. Remove one thing that does not serve the person.
