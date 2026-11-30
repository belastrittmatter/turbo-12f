#!/usr/bin/env bash
set -euo pipefail

REPO_URL="https://github.com/cone-labs/turbo-12f.git"
DIR="${1:-$(cd "$(dirname "$0")/.." && pwd)}"
BRANCH="${BRANCH:-$(git -C "$DIR" branch --show-current 2>/dev/null || true)}"
BRANCH="${BRANCH:-main}"
NODE_IMAGE="node:26-bookworm"
WEB_IMAGE="t12-web-blog:2"

step() { printf '\n==> %s\n' "$*"; }
stop() { printf '\n!! %s\n' "$*" >&2; exit 1; }

os="$(uname -s)"
case "$os" in
Darwin)
  major="$(sw_vers -productVersion | cut -d. -f1)"
  [ "$major" -ge 26 ] || stop "macOS 26 or later is required (this Mac runs $(sw_vers -productVersion))"
  step "Xcode Command Line Tools (git, clang)"
  if ! xcode-select -p >/dev/null 2>&1; then
    xcode-select --install || true
    stop "finish the Command Line Tools installer window, then rerun this script"
  fi
  ;;
Linux)
  command -v git >/dev/null || stop "install git with your package manager, then rerun this script"
  command -v curl >/dev/null || stop "install curl with your package manager, then rerun this script"
  ;;
*) stop "this script runs on macOS or Linux, not $os" ;;
esac

step "mise (installs the pinned toolchain; no Homebrew)"
export PATH="$HOME/.local/bin:$PATH"
if ! command -v mise >/dev/null 2>&1; then
  curl -fsSL https://mise.run | sh
fi
mise_bin="$(command -v mise)"
shell="$(basename "${SHELL:-bash}")"
case "$shell" in
zsh | bash) rc="$HOME/.${shell}rc" ;;
*) rc="" ;;
esac
if [ -n "$rc" ] && ! grep -q "mise activate $shell" "$rc" 2>/dev/null; then
  echo "eval \"\$($mise_bin activate $shell)\"" >>"$rc"
fi

step "Repository $REPO_URL ($BRANCH) in $DIR"
if [ ! -e "$DIR/.git" ]; then
  mkdir -p "$(dirname "$DIR")"
  git clone "$REPO_URL" "$DIR"
fi
git -C "$DIR" fetch origin
git -C "$DIR" checkout "$BRANCH"
if git -C "$DIR" ls-remote --exit-code --heads origin "$BRANCH" >/dev/null 2>&1; then
  git -C "$DIR" pull --ff-only origin "$BRANCH" ||
    printf '\n!! %s has diverged from origin/%s; not pulled, setup goes on with the local branch\n' "$BRANCH" "$BRANCH" >&2
fi
cd "$DIR"

step "Toolchain from mise.toml (go, node, bun, gh, agy, omp)"
mise trust mise.toml >/dev/null
mise install
eval "$(mise env -s bash)"
for tool in go node npm bun gh agy omp; do
  command -v "$tool" >/dev/null || stop "$tool is missing after mise install"
done
printf 'go %s, node %s, bun %s, gh %s, agy %s\n' "$(go env GOVERSION)" "$(node -v)" "$(bun -v)" \
  "$(gh --version | head -1 | cut -d' ' -f3)" "$(agy --version 2>/dev/null | head -1)"

step "GitHub sign-in (gh)"
if ! gh auth status >/dev/null 2>&1; then
  gh auth login --web --git-protocol https
fi
gh auth setup-git

ENV_FILE="${T12_ENV_FILE:-$HOME/.config/t12/env}"
step "Credentials file $ENV_FILE (the factory's programs load it; agent sessions never see it)"
if [ ! -f "$ENV_FILE" ]; then
  mkdir -p "$(dirname "$ENV_FILE")"
  (umask 077 && {
    cat <<'EOF'
# turbo-12f credentials and host settings: KEY=value, one per line. A variable set in the shell wins.
# Required: the factory keeps all its state in Neon Postgres. Paste the pooled connection string.
#DATABASE_URL=postgresql://USER:PASSWORD@HOST-pooler.REGION.aws.neon.tech/neondb?sslmode=require
# Required for project variables: 32 random bytes in base64 (`openssl rand -base64 32`), the same on every host
# that shares the database.
#T12_PROJECT_ENV_KEY=
# context7 library docs for the Engineer, Analyzer and Code review (optional; anonymous use works with limits).
#CONTEXT7_API_KEY=ctx7sk-...
# Email for t12 ui sign-in links and invites (shared use); without it links are printed in the t12 ui terminal.
#T12_SMTP_ADDR=smtp.example.com:587
#T12_SMTP_USER=factory@example.com
#T12_SMTP_PASSWORD=...
#T12_SMTP_FROM=factory@example.com
# Commands of agents and checks run in Docker.
T12_SANDBOX_ADAPTER=docker
# The unit tier's limit on this host: on Colima with an Intel Mac, npm and vitest alone take 5-9 s.
#T12_UNIT_LIMIT_S=30
# The agents' harness, model and reasoning effort, for projects created on this host (default: agy, gemini-4-neon, medium).
#T12_MODEL=gemini-4-neon
#T12_THINKING=medium
# For Claude through omp, with the Anthropic sign-in in omp's own profile (`omp`, then /login):
#T12_HARNESS=omp
#T12_MODEL=anthropic/claude-sonnet-5-5
#T12_OMP_PROFILE=default
# For Claude Code, with its own config directory (`CLAUDE_CONFIG_DIR=<dir> claude` once to log in):
#T12_HARNESS=claude
EOF
    printf '#CLAUDE_CONFIG_DIR=%s/.config/t12/claude\n' "$HOME"
    cat <<'EOF'
# Default added production source line cap per candidate for new projects (0 disables).
#T12_DIFF_CAP_LINES=800
EOF
  } >"$ENV_FILE")
fi
chmod 600 "$ENV_FILE"

env_val() {
  [ -f "$ENV_FILE" ] || return 0
  sed -n -E "/^[[:space:]]*(export[[:space:]]+)?$1[[:space:]]*=/{s/^[^=]*=[[:space:]]*//;s/[[:space:]]*\$//;s/^\"(.*)\"\$/\\1/;s/^'(.*)'\$/\\1/;p;q;}" "$ENV_FILE"
}

if [ -z "${DATABASE_URL:-$(env_val DATABASE_URL)}" ]; then
  printf '\n!! DATABASE_URL is not set: set it in %s (the pooled Neon connection string) before running t12;\n   setup goes on, but every t12 command stops without it\n' "$ENV_FILE" >&2
fi

source "$DIR/scripts/container-engine.sh"
t12_append_standard_paths

harness="${T12_HARNESS:-$(env_val T12_HARNESS)}"
case "$harness" in
  omp)
    step "omp sign-in (T12_HARNESS=omp: the agents run through omp)"
    omp_profile="${T12_OMP_PROFILE:-$(env_val T12_OMP_PROFILE)}"
    if [ "${omp_profile:-t12-worker}" = default ]; then
      echo "agents use omp's default profile; sign in once with \`omp\`, then /login"
    else
      echo "agents use omp's ${omp_profile:-t12-worker} profile; sign in once with \`omp --profile ${omp_profile:-t12-worker}\`, then /login"
    fi
    ;;
  claude)
    step "Claude Code sign-in (T12_HARNESS=claude: the agents run through claude)"
    command -v claude >/dev/null || stop "claude is not on PATH; install Claude Code, then rerun this script"
    claude_dir="${CLAUDE_CONFIG_DIR:-$(env_val CLAUDE_CONFIG_DIR)}"
    if [ -z "$claude_dir" ]; then
      stop "set CLAUDE_CONFIG_DIR in $ENV_FILE (for example $HOME/.config/t12/claude), run \`CLAUDE_CONFIG_DIR=<dir> claude\` once to log in, then rerun this script"
    fi
    case "$claude_dir" in
      '~'|'~/'*|*'$'*)
        stop "CLAUDE_CONFIG_DIR must be an expanded absolute path such as $HOME/.config/t12/claude (got $claude_dir; t12 does not expand ~ or \$HOME in $ENV_FILE)"
        ;;
      /*) ;;
      *)
        stop "CLAUDE_CONFIG_DIR must be an absolute path such as $HOME/.config/t12/claude (got $claude_dir)"
        ;;
    esac
    if [ ! -d "$claude_dir" ]; then
      stop "run \`CLAUDE_CONFIG_DIR=$claude_dir claude\` once in a terminal to log in, quit it, then rerun this script"
    fi
    printf 'using Claude Code config in %s\n' "$claude_dir"
    ;;
  ""|agy)
    step "agy sign-in (Gemini 4 Neon with medium reasoning is the default worker)"
    if [ ! -d "$HOME/.gemini/antigravity-cli" ]; then
      stop "run \`agy\` once in a terminal, sign in with the Google account in the browser, quit it, then rerun this script (or set T12_HARNESS=omp or T12_HARNESS=claude in $ENV_FILE)"
    fi
    ;;
  *)
    stop "unknown T12_HARNESS '$harness' (expected agy, omp, or claude)"
    ;;
esac

step "Docker (the cage for agents and checks)"
T12_CONTAINER_ENGINE="${T12_CONTAINER_ENGINE:-$(env_val T12_CONTAINER_ENGINE)}"
T12_COLIMA_PROFILE="${T12_COLIMA_PROFILE:-$(env_val T12_COLIMA_PROFILE)}"
export T12_CONTAINER_ENGINE T12_COLIMA_PROFILE
if ! t12_ensure_container_engine "setup" 1; then
  if [ "$os" = Linux ]; then
    stop "no Docker daemon answers. Start it and let your user reach it: sudo systemctl enable --now docker; sudo usermod -aG docker $USER (then log in again), and rerun this script"
  fi
  stop "no Docker daemon answers and colima failed or is not installed. Install Colima and the docker CLI (https://colima.run), or Docker Desktop, then rerun this script"
fi
t12_home="${T12_HOME:-$(env_val T12_HOME)}"
case "$t12_home" in
"~") t12_home="$HOME" ;;
"~/"*) t12_home="$HOME/${t12_home#~/}" ;;
esac
default_osv_cache="$HOME/t12/cache/osv"
if [ -n "$t12_home" ]; then
  default_osv_cache="$(dirname "${t12_home%/}")/cache/osv"
fi
OSV_CACHE="${T12_OSV_CACHE:-$default_osv_cache}"
bootstrap_args=(--repo-dir "$DIR" --osv-cache "$OSV_CACHE")
if [ -n "${T12_CONTAINER_USER:-}" ]; then
  bootstrap_args+=(--user "$T12_CONTAINER_USER")
fi
"$DIR/scripts/bootstrap-cages.sh" "${bootstrap_args[@]}" ||
  stop "failed to bootstrap Docker cage images and OSV cache"

step "Build the t12 ui app"
scripts/build-ui.sh

step "Build the factory"
go build -o bin/ ./cmd/...
ls bin

step "Unit tests (the e2e tier and live model tests are not run here)"
unit_failed=0
go test -short ./tests/unit/... ./internal/... ./cmd/... || unit_failed=1
unit_warning='!! some unit tests failed (see above); the factory is built, but setup did not pass'
[ "$unit_failed" = 0 ] || printf '\n%s\n' "$unit_warning" >&2

cat <<EOF

Done. The factory is in $DIR (branch $BRANCH), binaries in bin.
Next: read docs/hosting.md and docs/handover.md. Commands run caged in Docker with T12_SANDBOX_ADAPTER=docker;
web-blog projects run in $WEB_IMAGE (their cage_image), other node projects in $NODE_IMAGE.
EOF
if [ "$unit_failed" = 1 ]; then
  printf '\n%s\n' "$unit_warning" >&2
  exit 1
fi
