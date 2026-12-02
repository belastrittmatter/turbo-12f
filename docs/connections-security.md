# How connections are secured

A *connection* is the credential you give the factory so a run can act as you: your GitHub sign-in, an agy credential
(a Gemini API key, or a Google sign-in file on your personal account or under a Google Cloud project's licence) and an omp credential (an Anthropic key, an OpenAI key and/or omp's own
sign-in file). This page says exactly what happens to them.

## What is stored

Only what you add on the **Connections** page. Never your provider password. GitHub is the App's user token from signing
in with GitHub (and its refresh token); nothing else from your GitHub account is read beyond what the App's permissions
allow. The page shows which things are connected (for example "Anthropic API key"), never their values. The one
exception is whose licence agy runs on ("Personal Google account", "Google Cloud project my-proj (global)"): a project
ID and location are no secret, but they are sealed with the rest of the agy connection and written only into the
run's private agy settings.

## How it is stored

- Each credential is sealed with AES-256-GCM before it is written to the `user_connections` table. The sealing key is
  `T12_PROJECT_ENV_KEY`, the same key project variables use. It lives in the Operator's environment (a Vercel secret,
  or `~/.config/t12/env`), not in the database, so a copy of the database alone cannot be opened.
- The ciphertext is bound to its owner and kind (the email and `github`/`agy`/`omp` are authenticated data), so a row
  copied to another person's account does not open.
- A value is never returned to a browser, never put in a workflow input, a job record or a log. Command output the
  factory records is scrubbed of the values it handed to a run, and the cloud worker masks them in the Actions log.

## Who can use it

- Only runs **you** start. A run opens your connections when it starts and nobody else's; a teammate's run uses
  theirs. A run an observer or a webhook triggers on your conversation acts as the conversation's owner.
- Locally the run gets your files in a private directory (`T12_CREDENTIALS_HOME`, mode 0700) that is removed when the
  job ends. In the cloud the workflow dispatch carries only a random per-run reference (no secret, expiring in seven
  hours); the worker resolves it from the database.
- **Honest limit:** whoever operates the factory's server and holds `T12_PROJECT_ENV_KEY` can unseal what is stored,
  as they could read any secret the server uses. That is why we recommend a key made for the factory with a spending
  limit, rather than your primary credential.
- Factory-wide fallback credentials are **off**. Only if the Operator sets `T12_SHARED_CREDENTIALS=1` can an **Operator** with no
  GitHub connection of their own use the factory's GitHub account; a regular user never does. agy and omp are never shared:
  a conversation needs the starting person's own agy or omp, a retry or resume keeps using the starter's, and no run ever uses
  another member's or the factory's. A new project needs your own GitHub.

## Least privilege

- Prefer an **API key** to a sign-in file. A key can be limited (a spending cap, a project, specific permissions) and
  deleted on its own. A sign-in file carries everything that sign-in can do. agy and omp offer no third-party OAuth
  flow the factory could use instead, so there is no consent screen to narrow; pasting is the only way, and the page
  lets you choose the file rather than copy its contents.
  - Anthropic: [console.anthropic.com/settings/keys](https://console.anthropic.com/settings/keys)
  - OpenAI: [platform.openai.com/api-keys](https://platform.openai.com/api-keys)
  - Gemini: [aistudio.google.com/apikey](https://aistudio.google.com/apikey)
- GitHub uses the GitHub App's permissions (Contents, Pull requests, Issues, Administration, Repository creation, Workflows) and only on
  repositories where you installed the App.

## Seeing and revoking

- **Last used.** Each connection shows when a run last opened it ("Last used 3 hours ago", or "Not used by a run yet").
- **Test connection.** Asks the provider whether the credential still works (Anthropic and OpenAI: the model list;
  Gemini: the model list; GitHub: your user) without running anything or spending anything. A sign-in file cannot be
  checked that way; it is only looked over, and the page says so. The same goes for an agy Google Cloud project: its ID
  and location are checked for format, and only a run proves the licence is there.
- **Revoke.** *Disconnect* deletes the stored credential at once: the next run to start gets nothing. You can also remove
  a single key (for example only the OpenAI key) and keep the rest. A run that has already started keeps the copy it
  was given until it ends, so to stop one in progress also delete the key at the provider.
- A GitHub sign-in that can no longer be refreshed (the refresh token lapses after about six months) is shown as
  "Sign in again".

## For Operators

Set `T12_PROJECT_ENV_KEY` (base64 of 32 random bytes) on every environment, identical on Vercel and as a GitHub Actions
secret; without it nothing can be saved and the page says so. Rotating it makes stored connections unreadable: people
connect again. Report a problem as [SECURITY.md](../SECURITY.md) describes.
