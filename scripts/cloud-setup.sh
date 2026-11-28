#!/usr/bin/env bash
set -euo pipefail

OWNER="${1:-${T12_GITHUB_OWNER:-huyhuyhuy8s}}"
STATE_REPO="${T12_STATE_REPO:-${OWNER}/turbo-12f-state}"
WORKFLOW_REPO="${T12_WORKFLOW_REPO:-${OWNER}/turbo-12f}"

if ! command -v gh >/dev/null 2>&1; then
  echo "gh CLI is required" >&2
  exit 1
fi

echo "Checking state repo: ${STATE_REPO}"
if ! gh repo view "${STATE_REPO}" >/dev/null 2>&1; then
  gh repo create "${STATE_REPO}" --private --description "Single source of truth for turbo-12f state, requests, and evidence"
fi

echo "Setting GitHub Actions variables on ${WORKFLOW_REPO}"
gh variable set T12_STATE_REPO --repo "${WORKFLOW_REPO}" --body "${STATE_REPO}"
gh variable set T12_STATE_BRANCH --repo "${WORKFLOW_REPO}" --body "${T12_STATE_BRANCH:-main}"
gh variable set T12_GITHUB_OWNER --repo "${WORKFLOW_REPO}" --body "${OWNER}"

cat <<EOF
Done. Next steps:
1. Add GitHub Actions secrets on ${WORKFLOW_REPO}:
   - T12_GH_TOKEN (classic/fine-grained PAT with repo + workflow access to ${STATE_REPO} and product repos)
   - ANTHROPIC_API_KEY and/or GEMINI_API_KEY
2. Import ${WORKFLOW_REPO} into Vercel and set the environment variables in .env.vercel.example.
EOF
