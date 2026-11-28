#!/usr/bin/env bash
set -euo pipefail

source "$(cd "$(dirname "$0")" && pwd)/container-engine.sh"

HOME_EXPLICIT=0
[ -n "${T12_HOME:-}" ] && HOME_EXPLICIT=1
BRANCH_EXPLICIT=0
[ -n "${T12_UPDATE_BRANCH:-}" ] && BRANCH_EXPLICIT=1

T12_ROOT="${T12_ROOT:-}"
T12_HOME="${T12_HOME:-}"
T12_UI_ADDR="${T12_UI_ADDR:-127.0.0.1:8790}"
T12_DOCS_ADDR="${T12_DOCS_ADDR:-127.0.0.1:8791}"
T12_UPDATE_BRANCH="${T12_UPDATE_BRANCH:-main}"
T12_UPDATE_INTERVAL="${T12_UPDATE_INTERVAL:-180}"
T12_PUBLIC_URL="${T12_PUBLIC_URL:-}"
T12_COMPOSE_ENV_FILE="${T12_COMPOSE_ENV_FILE:-}"
T12_CONTAINER_ENGINE="${T12_CONTAINER_ENGINE:-}"
T12_COLIMA_PROFILE="${T12_COLIMA_PROFILE:-}"
CONTAINER_MODE=0
TRUST_TAILSCALE=0
NO_DOCS=0
NO_RELOAD=0

while [ $# -gt 0 ]; do
  case "$1" in
    --home)
      [ $# -ge 2 ] || { echo "install-launchagents: --home requires a value" >&2; exit 2; }
      T12_HOME="$2"; HOME_EXPLICIT=1; shift 2 ;;
    --root)
      [ $# -ge 2 ] || { echo "install-launchagents: --root requires a value" >&2; exit 2; }
      T12_ROOT="$2"; shift 2 ;;
    --addr)
      [ $# -ge 2 ] || { echo "install-launchagents: --addr requires a value" >&2; exit 2; }
      T12_UI_ADDR="$2"; shift 2 ;;
    --docs-addr)
      [ $# -ge 2 ] || { echo "install-launchagents: --docs-addr requires a value" >&2; exit 2; }
      T12_DOCS_ADDR="$2"; shift 2 ;;
    --url)
      [ $# -ge 2 ] || { echo "install-launchagents: --url requires a value" >&2; exit 2; }
      T12_PUBLIC_URL="$2"; shift 2 ;;
    --branch)
      [ $# -ge 2 ] || { echo "install-launchagents: --branch requires a value" >&2; exit 2; }
      T12_UPDATE_BRANCH="$2"; BRANCH_EXPLICIT=1; shift 2 ;;
    --interval)
      [ $# -ge 2 ] || { echo "install-launchagents: --interval requires a value" >&2; exit 2; }
      T12_UPDATE_INTERVAL="$2"; shift 2 ;;
    --env-file)
      [ $# -ge 2 ] || { echo "install-launchagents: --env-file requires a value" >&2; exit 2; }
      T12_COMPOSE_ENV_FILE="$2"; shift 2 ;;
    --engine)
      [ $# -ge 2 ] || { echo "install-launchagents: --engine requires a value" >&2; exit 2; }
      T12_CONTAINER_ENGINE="$2"; shift 2 ;;
    --colima-profile)
      [ $# -ge 2 ] || { echo "install-launchagents: --colima-profile requires a value" >&2; exit 2; }
      T12_COLIMA_PROFILE="$2"; shift 2 ;;
    --container) CONTAINER_MODE=1; shift ;;
    --trust-tailscale) TRUST_TAILSCALE=1; shift ;;
    --no-docs) NO_DOCS=1; shift ;;
    --no-reload) NO_RELOAD=1; shift ;;
    -h|--help)
      cat <<'EOF'
Usage: install-launchagents.sh [--url PUBLIC_URL] [--root DIR] [--home DIR] [--branch main] [--interval 180] [--trust-tailscale] [--no-docs] [--no-reload] [--container [--env-file FILE] [--engine auto|docker|colima] [--colima-profile PROFILE]]
EOF
      exit 0
      ;;
    *)
      echo "install-launchagents: unknown argument: $1" >&2
      exit 2
      ;;
  esac
done

case "$T12_UPDATE_INTERVAL" in
  ''|*[!0-9]*|0*)
    echo "install-launchagents: --interval must be a positive integer, got '$T12_UPDATE_INTERVAL'" >&2
    exit 2
    ;;
esac

t12_validate_engine "$T12_CONTAINER_ENGINE" "install-launchagents" || exit $?
t12_validate_profile "$T12_COLIMA_PROFILE" "install-launchagents" || exit $?

[ "$(uname -s)" = "Darwin" ] || { echo "install-launchagents: macOS only" >&2; exit 1; }
[ -n "${HOME:-}" ] || { echo "install-launchagents: HOME is not set" >&2; exit 1; }

T12_ROOT="${T12_ROOT:-$HOME/t12}"
T12_HOME="${T12_HOME:-$T12_ROOT/home}"

resolve_abs_path() {
  local p="$1"
  case "$p" in
    /*) ;;
    *) p="$PWD/$p" ;;
  esac
  local dir base
  dir="$(dirname "$p")"
  base="$(basename "$p")"
  if [ -d "$dir" ]; then
    dir="$(cd "$dir" && pwd -P)"
  fi
  printf '%s/%s\n' "${dir%/}" "$base"
}

AGENTS_DIR="$HOME/Library/LaunchAgents"
mkdir -p "$AGENTS_DIR" "$T12_ROOT"
mkdir -p -m 700 "$T12_HOME"
T12_ROOT="$(cd "$T12_ROOT" && pwd -P)"
T12_HOME="$(cd "$T12_HOME" && pwd -P)"

if [ "$CONTAINER_MODE" = 1 ]; then
  if [ -z "$T12_COMPOSE_ENV_FILE" ]; then
    T12_COMPOSE_ENV_FILE="${T12_ROOT}/compose.env"
  else
    T12_COMPOSE_ENV_FILE="$(resolve_abs_path "$T12_COMPOSE_ENV_FILE")"
  fi
  if [ "$NO_RELOAD" = 0 ]; then
    [ -f "$T12_COMPOSE_ENV_FILE" ] || {
      echo "install-launchagents: $T12_COMPOSE_ENV_FILE not found; create compose.env first" >&2
      exit 1
    }
    for req_script in autoupdate-docker.sh autoupdate.sh container-engine.sh; do
      [ -f "${T12_ROOT}/scripts/${req_script}" ] || {
        echo "install-launchagents: ${T12_ROOT}/scripts/${req_script} not found; run autoupdate-docker.sh --force --stage-only --link-current --seed-from first" >&2
        exit 1
      }
    done
  fi
else
  if [ "$NO_RELOAD" = 0 ] && [ ! -x "${T12_ROOT}/current/bin/t12-ui" ]; then
    echo "install-launchagents: ${T12_ROOT}/current/bin/t12-ui not found; run autoupdate.sh --seed-from first" >&2
    exit 1
  fi
fi

UI_PLIST="$AGENTS_DIR/com.t12.ui.plist"
DOCS_PLIST="$AGENTS_DIR/com.t12.docs.plist"
UPDATER_PLIST="$AGENTS_DIR/com.t12.updater.plist"

shopt -u patsub_replacement 2>/dev/null || true

xml_unescape() {
  local s="$1"
  local sq="'"
  local dq='"'
  s="${s//&lt;/<}"
  s="${s//&gt;/>}"
  s="${s//&quot;/$dq}"
  s="${s//&apos;/$sq}"
  s="${s//&amp;/&}"
  printf '%s' "$s"
}

xml_escape() {
  local s="$1"
  local sq="'"
  local dq='"'
  s="${s//&/&amp;}"
  s="${s//</&lt;}"
  s="${s//>/&gt;}"
  s="${s//$dq/&quot;}"
  s="${s//$sq/&apos;}"
  printf '%s' "$s"
}

BASE_PATH="/opt/homebrew/bin:/usr/local/bin:/Applications/Docker.app/Contents/Resources/bin:/usr/bin:/bin:/usr/sbin:/sbin"
UPDATER_PATH="${HOME}/.local/bin:${HOME}/.docker/bin:${BASE_PATH}"
X_BASE_PATH="$(xml_escape "$BASE_PATH")"
X_UPDATER_PATH="$(xml_escape "$UPDATER_PATH")"
X_T12_ROOT="$(xml_escape "$T12_ROOT")"
X_T12_HOME="$(xml_escape "$T12_HOME")"
X_UPDATE_BRANCH="$(xml_escape "$T12_UPDATE_BRANCH")"

ENGINE_ENV_XML=""
if [ -n "$T12_CONTAINER_ENGINE" ]; then
  X_CONTAINER_ENGINE="$(xml_escape "$T12_CONTAINER_ENGINE")"
  ENGINE_ENV_XML="${ENGINE_ENV_XML}"$'\n\t\t'"<key>T12_CONTAINER_ENGINE</key>"$'\n\t\t'"<string>${X_CONTAINER_ENGINE}</string>"
fi
if [ -n "$T12_COLIMA_PROFILE" ]; then
  X_COLIMA_PROFILE="$(xml_escape "$T12_COLIMA_PROFILE")"
  ENGINE_ENV_XML="${ENGINE_ENV_XML}"$'\n\t\t'"<key>T12_COLIMA_PROFILE</key>"$'\n\t\t'"<string>${X_COLIMA_PROFILE}</string>"
fi

reload_agent() {
  local label="$1"
  local plist="$2"
  local domain="$3"
  launchctl bootout "$domain/$label" >/dev/null 2>&1 || true
  for _ in $(seq 1 30); do
    launchctl print "$domain/$label" >/dev/null 2>&1 || break
    sleep 0.2
  done
  local attempt
  for attempt in 1 2 3 4 5; do
    if launchctl bootstrap "$domain" "$plist" 2>/dev/null; then
      return 0
    fi
    sleep 0.5
  done
  launchctl bootstrap "$domain" "$plist"
}

write_updater_plist() {
  local script_path="$1" run_at_load="$2" extra_env_xml="$3"
  local optional_env_xml=""
  if [ "$CONTAINER_MODE" = 0 ] || [ "$HOME_EXPLICIT" = 1 ]; then
    optional_env_xml="${optional_env_xml}"$'\n\t\t'"<key>T12_HOME</key>"$'\n\t\t'"<string>${X_T12_HOME}</string>"
  fi
  if [ "$CONTAINER_MODE" = 0 ] || [ "$BRANCH_EXPLICIT" = 1 ]; then
    optional_env_xml="${optional_env_xml}"$'\n\t\t'"<key>T12_UPDATE_BRANCH</key>"$'\n\t\t'"<string>${X_UPDATE_BRANCH}</string>"
  fi
  local x_script
  x_script="$(xml_escape "$script_path")"
  cat >"$UPDATER_PLIST" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>EnvironmentVariables</key>
	<dict>
		<key>PATH</key>
		<string>${X_UPDATER_PATH}</string>
		<key>T12_ROOT</key>
		<string>${X_T12_ROOT}</string>${optional_env_xml}${extra_env_xml}${ENGINE_ENV_XML}
	</dict>
	<key>Label</key>
	<string>com.t12.updater</string>
	<key>ProgramArguments</key>
	<array>
		<string>/usr/bin/env</string>
		<string>bash</string>
		<string>${x_script}</string>
	</array>
	<key>RunAtLoad</key>
	<${run_at_load}/>
	<key>StartInterval</key>
	<integer>${T12_UPDATE_INTERVAL}</integer>
	<key>StandardErrorPath</key>
	<string>${X_T12_ROOT}/updater.log</string>
	<key>StandardOutPath</key>
	<string>${X_T12_ROOT}/updater.log</string>
	<key>WorkingDirectory</key>
	<string>${X_T12_ROOT}</string>
</dict>
</plist>
EOF
}

if [ "$CONTAINER_MODE" = 1 ]; then
  X_COMPOSE_ENV_FILE="$(xml_escape "$T12_COMPOSE_ENV_FILE")"
  EXTRA_ENV_XML=$'\n\t\t'"<key>T12_COMPOSE_ENV_FILE</key>"$'\n\t\t'"<string>${X_COMPOSE_ENV_FILE}</string>"
  write_updater_plist "${T12_ROOT}/scripts/autoupdate-docker.sh" "true" "$EXTRA_ENV_XML"
  if [ "$NO_RELOAD" = 1 ]; then
    echo "wrote container updater LaunchAgent without reloading (--no-reload)"
    exit 0
  fi
  DOMAIN="gui/$(id -u)"
  launchctl bootout "$DOMAIN/com.t12.ui" >/dev/null 2>&1 || true
  launchctl bootout "$DOMAIN/com.t12.docs" >/dev/null 2>&1 || true
  rm -f "$UI_PLIST" "$DOCS_PLIST"
  reload_agent "com.t12.updater" "$UPDATER_PLIST" "$DOMAIN"
  echo "installed and started container updater com.t12.updater (env: $T12_COMPOSE_ENV_FILE)"
  exit 0
fi

if [ -z "$T12_PUBLIC_URL" ] && [ -f "$UI_PLIST" ]; then
  raw_url="$(sed -n '/--url/{n;s|.*<string>\(.*\)</string>.*|\1|p;q;}' "$UI_PLIST" || true)"
  if [ -n "$raw_url" ]; then
    T12_PUBLIC_URL="$(xml_unescape "$raw_url")"
  fi
fi
if [ -z "$T12_PUBLIC_URL" ]; then
  T12_PUBLIC_URL="http://${T12_UI_ADDR}"
fi

MISE_BIN="${MISE_BIN:-$HOME/.local/bin/mise}"
if [ ! -x "$MISE_BIN" ]; then
  MISE_BIN="$(command -v mise || true)"
fi
if [ -z "$MISE_BIN" ] || [ ! -x "$MISE_BIN" ]; then
  echo "install-launchagents: mise not found on PATH; install mise first" >&2
  exit 1
fi

TRUST_ARG=""
if [ "$TRUST_TAILSCALE" = 1 ]; then
  TRUST_ARG=$'\n\t\t<string>--trust-tailscale</string>'
fi

X_MISE_BIN="$(xml_escape "$MISE_BIN")"
X_UI_ADDR="$(xml_escape "$T12_UI_ADDR")"
X_DOCS_ADDR="$(xml_escape "$T12_DOCS_ADDR")"
X_PUBLIC_URL="$(xml_escape "$T12_PUBLIC_URL")"

cat >"$UI_PLIST" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>EnvironmentVariables</key>
	<dict>
		<key>PATH</key>
		<string>${X_BASE_PATH}</string>${ENGINE_ENV_XML}
	</dict>
	<key>KeepAlive</key>
	<true/>
	<key>ThrottleInterval</key>
	<integer>2</integer>
	<key>Label</key>
	<string>com.t12.ui</string>
	<key>ProgramArguments</key>
	<array>
		<string>${X_MISE_BIN}</string>
		<string>exec</string>
		<string>-C</string>
		<string>${X_T12_ROOT}/current</string>
		<string>--</string>
		<string>${X_T12_ROOT}/current/bin/t12-ui</string>
		<string>--home</string>
		<string>${X_T12_HOME}</string>
		<string>--addr</string>
		<string>${X_UI_ADDR}</string>
		<string>--url</string>
		<string>${X_PUBLIC_URL}</string>${TRUST_ARG}
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>StandardErrorPath</key>
	<string>${X_T12_ROOT}/ui.log</string>
	<key>StandardOutPath</key>
	<string>${X_T12_ROOT}/ui.log</string>
	<key>WorkingDirectory</key>
	<string>${X_T12_ROOT}</string>
</dict>
</plist>
EOF

UPDATE_DOCS=1
if [ "$NO_DOCS" = 0 ]; then
  cat >"$DOCS_PLIST" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>EnvironmentVariables</key>
	<dict>
		<key>PATH</key>
		<string>${X_BASE_PATH}</string>
	</dict>
	<key>KeepAlive</key>
	<true/>
	<key>ThrottleInterval</key>
	<integer>2</integer>
	<key>Label</key>
	<string>com.t12.docs</string>
	<key>ProgramArguments</key>
	<array>
		<string>${X_T12_ROOT}/current/bin/t12-ui</string>
		<string>--serve-dir</string>
		<string>${X_T12_ROOT}/current/docs-out</string>
		<string>--addr</string>
		<string>${X_DOCS_ADDR}</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>StandardErrorPath</key>
	<string>${X_T12_ROOT}/docs.log</string>
	<key>StandardOutPath</key>
	<string>${X_T12_ROOT}/docs.log</string>
	<key>WorkingDirectory</key>
	<string>${X_T12_ROOT}</string>
</dict>
</plist>
EOF
else
  UPDATE_DOCS=0
  rm -f "$DOCS_PLIST"
fi

NATIVE_ENV_XML=$'\n\t\t'"<key>T12_UI_ADDR</key>"$'\n\t\t'"<string>${X_UI_ADDR}</string>"$'\n\t\t'"<key>T12_DOCS_ADDR</key>"$'\n\t\t'"<string>${X_DOCS_ADDR}</string>"$'\n\t\t'"<key>T12_UPDATE_DOCS</key>"$'\n\t\t'"<string>${UPDATE_DOCS}</string>"
write_updater_plist "${T12_ROOT}/current/scripts/autoupdate.sh" "false" "$NATIVE_ENV_XML"

if [ "$NO_RELOAD" = 1 ]; then
  echo "wrote LaunchAgents without reloading (--no-reload)"
  exit 0
fi

DOMAIN="gui/$(id -u)"
reload_agent "com.t12.ui" "$UI_PLIST" "$DOMAIN"
if [ "$NO_DOCS" = 0 ]; then
  reload_agent "com.t12.docs" "$DOCS_PLIST" "$DOMAIN"
  echo "installed and started com.t12.ui, com.t12.docs, and com.t12.updater (url: $T12_PUBLIC_URL)"
else
  launchctl bootout "$DOMAIN/com.t12.docs" >/dev/null 2>&1 || true
  echo "installed and started com.t12.ui and com.t12.updater (docs disabled; url: $T12_PUBLIC_URL)"
fi
reload_agent "com.t12.updater" "$UPDATER_PLIST" "$DOMAIN"
