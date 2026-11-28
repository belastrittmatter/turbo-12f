# Cloud Hosting (Vercel + GitHub Actions + GitHub SSoT)

Run `turbo-12f` with zero local machine limits:

- **Vercel (UI + API):** Serves the React SPA from `internal/ui/web/dist` and the Go serverless handler at `api/index.go`. Fast Context Creator turns (`ask`, `answer`, `issues`), approvals, sign-offs, and read views run directly on Vercel using `GEMINI_API_KEY` or `ANTHROPIC_API_KEY`.
- **GitHub State Repo (Single Source of Truth):** Every `requests/<id>/events.jsonl`, `reports/`, `decisions/`, `evidence/`, `access/`, `release/`, and `products.json` lives in a private GitHub repository (`T12_STATE_REPO`). Vercel hydrates from GitHub and commits mutations atomically via the GitHub Git Data API.
- **GitHub Actions Workers (`.github/workflows/t12-worker.yml`):** Long-running build, verification, and release steps (`confirm`, `run`, `release merge`, `connect`, `init-product`, `config`) run in `ubuntu-latest` cloud runners via `cmd/t12-cloud-worker`, checkpointing progress back to `T12_STATE_REPO` and pushing product code to product GitHub repos.

## Setup

1. Create a private state repository (for example `huyhuyhuy8s/turbo-12f-state`) and configure workflow variables:
   ```sh
   ./scripts/cloud-setup.sh huyhuyhuy8s
   ```
2. Set GitHub Actions secrets on your factory repo (`T12_WORKFLOW_REPO`):
   - `T12_GH_TOKEN`: GitHub PAT with `repo` and `workflow` scope (able to push to `T12_STATE_REPO` and product repos).
   - `ANTHROPIC_API_KEY` and/or `GEMINI_API_KEY`: LLM API key for worker lanes.
3. Deploy to Vercel:
   - Import the `turbo-12f` repository in Vercel (`vercel.json` configures the Bun build and Go `api/index.go` function).
   - Add the environment variables from `.env.vercel.example` (`GITHUB_TOKEN`, `T12_STATE_REPO`, `T12_WORKFLOW_REPO`, `T12_OPERATOR_EMAIL`, `T12_OPERATOR_PASSWORD`, and `GEMINI_API_KEY` or `ANTHROPIC_API_KEY`).
4. Open your Vercel URL and sign in with `T12_OPERATOR_EMAIL` and `T12_OPERATOR_PASSWORD`.
