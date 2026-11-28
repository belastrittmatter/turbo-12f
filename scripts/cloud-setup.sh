#!/usr/bin/env bash
set -euo pipefail

MODE="init"
if [ "${1:-}" = "--agy-oauth" ]; then
  MODE="agy-oauth"
  shift
elif [ "${1:-}" = "--staging" ]; then
  MODE="staging"
  shift
fi

OWNER="${1:-${T12_GITHUB_OWNER:-huyhuyhuy8s}}"
STATE_REPO="${T12_STATE_REPO:-${OWNER}/turbo-12f-state}"
WORKFLOW_REPO="${T12_WORKFLOW_REPO:-${OWNER}/turbo-12f}"

if ! command -v gh >/dev/null 2>&1; then
  echo "gh CLI is required" >&2
  exit 1
fi

upload_agy_secrets() {
  local home_dir="$1"
  local tok_file="$home_dir/.gemini/antigravity-cli/antigravity-oauth-token"
  local scope_file="$home_dir/.config/antigravity/credential-user-scope"
  local count=0
  if [ ! -s "$tok_file" ]; then
    echo "No non-empty antigravity-oauth-token found at $tok_file" >&2
    return 1
  fi
  base64 < "$tok_file" | tr -d '\n' | gh secret set AGY_OAUTH_TOKEN_B64 --repo "${WORKFLOW_REPO}"
  count=$((count + 1))
  if [ -s "$scope_file" ]; then
    base64 < "$scope_file" | tr -d '\n' | gh secret set AGY_CREDENTIAL_USER_SCOPE_B64 --repo "${WORKFLOW_REPO}"
    count=$((count + 1))
  fi
  echo "Uploaded ${count} agy OAuth secret file(s) to ${WORKFLOW_REPO}."
}

if [ "$MODE" = "agy-oauth" ]; then
  if [ -s "$HOME/.gemini/antigravity-cli/antigravity-oauth-token" ]; then
    upload_agy_secrets "$HOME"
    exit 0
  fi
  if ! command -v agy >/dev/null 2>&1; then
    echo "agy CLI is required on PATH to run headless OAuth login" >&2
    exit 1
  fi
  TMP_AGY_HOME="$(mktemp -d)"
  trap 'rm -rf "$TMP_AGY_HOME"' EXIT
  echo "Desktop agy stores tokens in the OS keyring rather than on disk."
  echo "Starting one-time headless agy OAuth sign-in into a temporary directory..."
  echo "Open the printed Google URL in your browser and paste the authorization code."
  env -i \
    PATH="$PATH" \
    HOME="$TMP_AGY_HOME" \
    XDG_CONFIG_HOME="$TMP_AGY_HOME/.config" \
    XDG_DATA_HOME="$TMP_AGY_HOME/.local/share" \
    XDG_CACHE_HOME="$TMP_AGY_HOME/.cache" \
    DBUS_SESSION_BUS_ADDRESS="unix:path=/nonexistent" \
    TERM="${TERM:-xterm-256color}" \
    agy --model "${T12_MODEL:-gemini-4-neon}" --effort low -p "Reply with the single word: ready"
  upload_agy_secrets "$TMP_AGY_HOME"
  exit 0
fi

if [ "$MODE" = "staging" ]; then
  STAGING_REPO="${T12_STAGING_STATE_REPO:-${STATE_REPO}}"
  STAGING_BRANCH="${T12_STAGING_STATE_BRANCH:-staging}"
  echo "Setting up isolated factory staging branch '${STAGING_BRANCH}' in ${STAGING_REPO}..."
  if ! gh repo view "${STAGING_REPO}" >/dev/null 2>&1; then
    gh repo create "${STAGING_REPO}" --private --description "Isolated staging state repository for turbo-12f sandbox testing"
  fi
  BASE_SHA="$(gh api "repos/${STAGING_REPO}/git/ref/heads/main" --jq '.object.sha' 2>/dev/null || true)"
  if [ -n "$BASE_SHA" ]; then
    if ! gh api "repos/${STAGING_REPO}/git/ref/heads/${STAGING_BRANCH}" >/dev/null 2>&1; then
      gh api --method POST "repos/${STAGING_REPO}/git/refs" -f "ref=refs/heads/${STAGING_BRANCH}" -f "sha=${BASE_SHA}" >/dev/null
      echo "Created staging state branch '${STAGING_BRANCH}' from main."
    else
      echo "Staging state branch '${STAGING_BRANCH}' already exists."
    fi
  else
    echo "Initialize main in ${STAGING_REPO} first, or let Vercel staging bootstrap branch '${STAGING_BRANCH}'."
  fi
  cat <<EOF

Staging sandbox is ready. Next steps:
1. Create a 'staging' branch in ${WORKFLOW_REPO} (or connect Vercel Preview builds to your test branch).
2. Copy .env.staging.example variables to your Vercel Preview/Staging environment:
   - T12_ENV=staging
   - T12_STATE_REPO=${STAGING_REPO}
   - T12_STAGING_STATE_BRANCH=${STAGING_BRANCH}
   - T12_ALLOWED_REPOS=${OWNER}/*-sandbox,${OWNER}/test-* (recommended safety filter)
EOF
  exit 0
fi

echo "Checking state repo: ${STATE_REPO}"
if ! gh repo view "${STATE_REPO}" >/dev/null 2>&1; then
  gh repo create "${STATE_REPO}" --private --description "Single source of truth for turbo-12f state, requests, and evidence"
fi

echo "Setting GitHub Actions variables on ${WORKFLOW_REPO}"
gh variable set T12_STATE_REPO --repo "${WORKFLOW_REPO}" --body "${STATE_REPO}"
gh variable set T12_STATE_BRANCH --repo "${WORKFLOW_REPO}" --body "${T12_STATE_BRANCH:-main}"
gh variable set T12_GITHUB_OWNER --repo "${WORKFLOW_REPO}" --body "${OWNER}"
gh variable set T12_HARNESS --repo "${WORKFLOW_REPO}" --body "${T12_HARNESS:-agy}"
gh variable set T12_MODEL --repo "${WORKFLOW_REPO}" --body "${T12_MODEL:-gemini-4-neon}"
gh variable set T12_THINKING --repo "${WORKFLOW_REPO}" --body "${T12_THINKING:-medium}"

cat <<EOF
Done. Next steps:
1. Upload your agy OAuth credentials to GitHub Actions secrets on ${WORKFLOW_REPO}:
   ./scripts/cloud-setup.sh --agy-oauth ${OWNER}
   Also add T12_GH_TOKEN (PAT with repo + workflow scope for ${STATE_REPO} and product repos).
2. Import ${WORKFLOW_REPO} into Vercel and set the environment variables in .env.vercel.example
   (including T12_AGY_OAUTH=1 and T12_CLOUD_ASK_MODE=worker for OAuth-only mode).
EOF
