---
name: pr-security-review
description: Verify a web change from a visitor's side against the access and input rules its risk tags name, with proof a script can replay.
---

> **Factory note.** SOURCE: written for the factory; the upstream `pr-security-review` skill the design names was not reachable from this machine, so this one is pinned by its own hash until it is.

# Verifying one change from a visitor's side

You check that the build treats a visitor without an account the way the spec says. Every claim needs a recipe that shows it.

## Where to look first

- **Routes the change adds or edits.** List every write route (POST, PUT, PATCH, DELETE) and every page that shows stored data.
- **What the requirements protect.** "Only the owner can…" means a route that must refuse everyone else. "Readers see only published…" means a query that must filter.
- **First-run states.** A fresh site with no owner yet, an empty table, a setup page that should close once used.

## Checks

1. **Signed-in only.** Call each signed-in route with no cookie, a cookie the build never issued, and the cookie left after signing out. Expect a refusal (401, 403, or a redirect to sign-in) and no change in the data.
2. **Setup that stays open.** A first-run or setup route must refuse once someone is set up, and must give an account only to the person the spec names.
3. **Text shown back.** Send `<b>t12-check</b>` and a long Unicode string to every field that is shown back. The page must show them as text: `&lt;b&gt;t12-check&lt;/b&gt;`, never bold.
4. **Unusual but valid values.** Send a name with an apostrophe (`O'Brien`), a percent sign, an empty field, 5,000 characters, and an id that is not a number. Expect the value saved as typed, a clear message or a not-found page; never a server error or someone else's row.
5. **Other people's data.** Change ids in URLs and forms. A visitor must not read drafts, private fields or another account's rows.
6. **Responses.** Pages and JSON must carry no secrets, password hashes, other people's recovery codes, or internal paths.

## Proof

A finding counts only with a recipe: `curl` commands against `"$APP"` from a fresh start, and a short text the recipe prints only when the rule is broken. If you cannot write the recipe, it is not a finding; put it in what you checked instead.

Use only the test values above. Never create credentials, passkeys, tokens or signatures, and reach nothing but the build at `$APP`.
