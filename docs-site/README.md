# turbo-12f documentation site

Static [Fumadocs](https://fumadocs.dev) site for `factory/` (`turbo-12f`). MDX pages live under `content/docs/`, embed interactive animated diagrams defined in `components/mdx/diagrams/`, follow [WRITING_STYLE.md](./WRITING_STYLE.md), and publish agent guides at `../llms.txt`, `/llms.txt`, `/llms-full.txt`, and `/llms.mdx/docs/<slug>.md`.

## Commands

Run from `factory/docs-site/` using Bun (`1.4.5` in `../../mise.toml`):

```sh
bun install
bun run verify:diagrams
bun run check:llms
bun run types:check
bun run build
```

| Command | Purpose |
| --- | --- |
| `bun install` | Install site dependencies |
| `bun run dev` | Start local Next.js dev server at `http://localhost:3000` |
| `bun run verify:diagrams` | Check diagram specs, layout bounds, `codeRef` targets, and MDX references |
| `bun run sync:llms` | Regenerate `../llms.txt` from `meta.json` and MDX frontmatter |
| `bun run check:llms` | Verify `../llms.txt` matches MDX frontmatter and `meta.json` |
| `bun run types:check` | Run `next typegen` and `tsc --noEmit` |
| `bun run build` | Export static HTML, assets, and static search index to `out/` |
| `bun run start` | Serve the exported `out/` directory locally |

Set `NEXT_PUBLIC_SITE_URL` when building for production so generated `og:image` tags resolve to your public origin instead of `http://localhost:3000`. In dev mode, `next.config.ts` allows loopback, LAN/Tailscale IPv4 wildcards, and `*.local`; set `ALLOWED_DEV_ORIGINS` to comma-separated bare hostnames (no scheme or port, for example `docs.example.com,*.trycloudflare.com`) for extra proxy or tunnel hosts.
