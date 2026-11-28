#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
source "$SCRIPT_DIR/container-engine.sh"
t12_append_standard_paths

MODE="${T12_AUTOUPDATE_MODE:-native}"
FORCE=0
STAGE_ONLY=0
LINK_CURRENT=0
OVERRIDE_REF=""
SEED_FROM=""
ENV_FILE_ARG=""
ENGINE_ARG=""
COLIMA_PROFILE_ARG=""

arg_prefix() {
  if [ "$MODE" = "docker" ]; then
    printf 'autoupdate-docker'
  else
    printf 'autoupdate'
  fi
}

need_val() {
  [ "$2" -ge 2 ] || { echo "$(arg_prefix): $1 requires a ${3:-value}" >&2; exit 2; }
}

while [ $# -gt 0 ]; do
  case "$1" in
    --docker) MODE="docker"; shift ;;
    --mode) need_val "$1" $#; MODE="$2"; shift 2 ;;
    --force) FORCE=1; shift ;;
    --stage-only) STAGE_ONLY=1; shift ;;
    --link-current) LINK_CURRENT=1; shift ;;
    --ref) need_val "$1" $#; OVERRIDE_REF="$2"; shift 2 ;;
    --seed-from) need_val "$1" $# directory; SEED_FROM="$2"; shift 2 ;;
    --env-file) need_val "$1" $# file; ENV_FILE_ARG="$2"; shift 2 ;;
    --engine) need_val "$1" $#; ENGINE_ARG="$2"; shift 2 ;;
    --colima-profile) need_val "$1" $#; COLIMA_PROFILE_ARG="$2"; shift 2 ;;
    -h|--help)
      printf 'Usage: %s.sh [--docker] [--force] [--stage-only [--link-current]] [--ref GIT_REF] [--seed-from DIR] [--env-file FILE] [--engine auto|docker|colima] [--colima-profile PROFILE]\n' "$(arg_prefix)"
      exit 0 ;;
    *) echo "$(arg_prefix): unknown argument: $1" >&2; exit 2 ;;
  esac
done

case "$MODE" in
  native) LOG_PREFIX="autoupdate" ;;
  docker) LOG_PREFIX="autoupdate-docker" ;;
  *) echo "autoupdate: unknown mode '$MODE' (expected native or docker)" >&2; exit 2 ;;
esac

log() { printf '%s %s: %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$LOG_PREFIX" "$*"; }
log_err() { printf '%s %s: %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$LOG_PREFIX" "$*" >&2; }
run_unlocked() { "$@" 9>&-; }

load_env_file() {
  local f="$1" line key val expand_home
  [ -f "$f" ] || return 0
  while IFS= read -r line || [ -n "$line" ]; do
    line="${line#"${line%%[![:space:]]*}"}"
    line="${line%"${line##*[![:space:]]}"}"
    [ -z "$line" ] && continue
    case "$line" in
      \#*) continue ;;
      export[[:space:]]*) line="${line#export}"; line="${line#"${line%%[![:space:]]*}"}" ;;
    esac
    case "$line" in
      *=*)
        key="${line%%=*}"
        val="${line#*=}"
        key="${key%"${key##*[![:space:]]}"}"
        val="${val#"${val%%[![:space:]]*}"}"
        expand_home=1
        case "$val" in
          \"*\") [ ${#val} -ge 2 ] && val="${val:1:${#val}-2}" ;;
          \'*\') [ ${#val} -ge 2 ] && val="${val:1:${#val}-2}"; expand_home=0 ;;
        esac
        if [ "$expand_home" = 1 ] && [ -n "${HOME:-}" ]; then
          case "$val" in
            '$HOME') val="$HOME" ;;
            '$HOME/'*) val="$HOME/${val#'$HOME/'}" ;;
            '${HOME}') val="$HOME" ;;
            '${HOME}/'*) val="$HOME/${val#'${HOME}/'}" ;;
          esac
        fi
        if [[ "$key" =~ ^[A-Za-z_][A-Za-z0-9_]*$ ]] && [ -z "${!key+x}" ]; then
          export "$key=$val"
        fi ;;
    esac
  done < "$f"
}

resolved_env_file="$ENV_FILE_ARG"
if [ "$MODE" = "docker" ]; then
  default_root="$(t12_default_root)"
  resolved_env_file="${resolved_env_file:-${T12_COMPOSE_ENV_FILE:-}}"
  if [ -z "$resolved_env_file" ] && [ -f "${T12_ROOT:-$default_root}/compose.env" ]; then
    resolved_env_file="${T12_ROOT:-$default_root}/compose.env"
  fi
fi
if [ -n "$resolved_env_file" ]; then
  [ -f "$resolved_env_file" ] || { echo "${LOG_PREFIX}: env file not found: $resolved_env_file" >&2; exit 2; }
  load_env_file "$resolved_env_file"
  if [ "$MODE" = "docker" ]; then
    resolved_env_dir="$(cd "$(dirname "$resolved_env_file")" && pwd -P)"
    T12_COMPOSE_ENV_FILE="$resolved_env_dir/$(basename "$resolved_env_file")"
  fi
fi

[ -n "$ENGINE_ARG" ] && T12_CONTAINER_ENGINE="$ENGINE_ARG"
[ -n "$COLIMA_PROFILE_ARG" ] && T12_COLIMA_PROFILE="$COLIMA_PROFILE_ARG"
T12_CONTAINER_ENGINE="${T12_CONTAINER_ENGINE:-auto}"
T12_COLIMA_PROFILE="${T12_COLIMA_PROFILE:-}"
t12_validate_engine "$T12_CONTAINER_ENGINE" "$LOG_PREFIX" || exit $?
t12_validate_profile "$T12_COLIMA_PROFILE" "$LOG_PREFIX" || exit $?
export T12_CONTAINER_ENGINE T12_COLIMA_PROFILE

T12_REPO_URL="${T12_REPO_URL:-https://github.com/All-Chat-Bridge-for-CRM/ConvoRelay.git}"
T12_UPDATE_BRANCH="${T12_UPDATE_BRANCH:-main}"
T12_WAIT_PREVIEW="${T12_WAIT_PREVIEW:-0}"
T12_KEEP_RELEASES="${T12_KEEP_RELEASES:-3}"
T12_UPDATE_SKIP_TESTS="${T12_UPDATE_SKIP_TESTS:-0}"
T12_MAX_COMMIT_FAILURES="${T12_MAX_COMMIT_FAILURES:-3}"
T12_HEALTH_INTERVAL="${T12_HEALTH_INTERVAL:-1}"
T12_ROLLBACK_HEALTH_ATTEMPTS="${T12_ROLLBACK_HEALTH_ATTEMPTS:-20}"

LOCK_OWNED=0
LOCK_PID_WRITTEN=0
RECOVER_OWNED=0
RECOVER_PID_WRITTEN=0
STAGING=""

release_lock_dir() {
  local dir="$1" pid_written="$2" pid_in_lock=""
  pid_in_lock="$(cat "$dir/pid" 2>/dev/null || true)"
  if [ "$pid_in_lock" = "$$" ] || { [ "$pid_written" = 0 ] && [ -z "$pid_in_lock" ]; }; then
    rm -rf "$dir"
  fi
}

cleanup() {
  rm -f "${T12_ROOT:-}/.current.tmp.$$"
  [ -n "$STAGING" ] && [ -d "$STAGING" ] && rm -rf "$STAGING"
  [ "$RECOVER_OWNED" = 1 ] && release_lock_dir "$RECOVER_DIR" "$RECOVER_PID_WRITTEN"
  [ "$LOCK_OWNED" = 1 ] && release_lock_dir "$LOCK_DIR" "$LOCK_PID_WRITTEN" || true
}
trap cleanup EXIT

write_pid_file() {
  local dir="$1"
  if ! printf '%s\n' "$$" > "$dir/pid.tmp.$$" || ! mv -f "$dir/pid.tmp.$$" "$dir/pid"; then
    rm -f "$dir/pid.tmp.$$" 2>/dev/null || true
    return 1
  fi
}

lock_still_stale() {
  local expected_id="$1" expected_pid="$2" cur_id="" cur_pid=""
  cur_id="$(ls -id "$LOCK_DIR" 2>/dev/null || true)"
  [ -n "$cur_id" ] && [ "$cur_id" = "$expected_id" ] || return 1
  cur_pid="$(cat "$LOCK_DIR/pid" 2>/dev/null || true)"
  if [ -n "$expected_pid" ]; then
    [ "$cur_pid" = "$expected_pid" ] && ! kill -0 "$cur_pid" 2>/dev/null
  else
    [ -z "$cur_pid" ]
  fi
}

acquire_lock() {
  if command -v flock >/dev/null 2>&1; then
    exec 9>"$LOCK_FILE"
    if ! flock -n 9; then
      log "another updater process is already running; skipping"
      exit 0
    fi
    return 0
  fi
  local attempt=0 existing_pid="" lock_id="" wait_i=0 disappeared=0 rec_pid="" reclaimed=0
  while [ "$attempt" -lt 4 ]; do
    attempt=$((attempt + 1))
    if mkdir "$LOCK_DIR" 2>/dev/null; then
      LOCK_OWNED=1
      write_pid_file "$LOCK_DIR"
      LOCK_PID_WRITTEN=1
      return 0
    fi
    existing_pid="" lock_id="" wait_i=0 disappeared=0
    while [ "$wait_i" -lt 10 ]; do
      if [ ! -d "$LOCK_DIR" ]; then disappeared=1; break; fi
      lock_id="$(ls -id "$LOCK_DIR" 2>/dev/null || true)"
      existing_pid="$(cat "$LOCK_DIR/pid" 2>/dev/null || true)"
      [ -n "$existing_pid" ] && break
      sleep 0.2
      wait_i=$((wait_i + 1))
    done
    [ "$disappeared" = 1 ] && continue
    if [ -n "$existing_pid" ] && kill -0 "$existing_pid" 2>/dev/null; then
      log "another updater process ($existing_pid) is already running; skipping"
      exit 0
    fi
    if [ -d "$RECOVER_DIR" ]; then
      rec_pid="$(cat "$RECOVER_DIR/pid" 2>/dev/null || true)"
      if { [ -n "$rec_pid" ] && ! kill -0 "$rec_pid" 2>/dev/null; } || [ -n "$(find "$RECOVER_DIR" -maxdepth 0 -mmin +1 2>/dev/null || true)" ]; then
        mv "$RECOVER_DIR" "${RECOVER_DIR}.stale.$$" 2>/dev/null || true
        rm -rf "${RECOVER_DIR}.stale.$$"
        sleep 0.2
        continue
      fi
    fi
    RECOVER_PID_WRITTEN=0
    if mkdir "$RECOVER_DIR" 2>/dev/null; then
      RECOVER_OWNED=1
      write_pid_file "$RECOVER_DIR"
      RECOVER_PID_WRITTEN=1
      reclaimed=0
      if lock_still_stale "$lock_id" "$existing_pid" && write_pid_file "$LOCK_DIR" 2>/dev/null; then
        LOCK_OWNED=1
        LOCK_PID_WRITTEN=1
        reclaimed=1
      fi
      release_lock_dir "$RECOVER_DIR" "$RECOVER_PID_WRITTEN"
      RECOVER_OWNED=0
      RECOVER_PID_WRITTEN=0
      [ "$reclaimed" = 1 ] && return 0
    fi
    sleep 0.1
  done
  log "another updater process acquired the lock concurrently; skipping"
  exit 0
}

skip_once() {
  local file="$1" marker="$2" msg="$3"
  if [ "$(cat "$file" 2>/dev/null || true)" != "$marker" ]; then
    printf '%s\n' "$marker" > "$file"
    log "$msg"
  fi
  exit 0
}

record_failed() { printf '%s\n' "$1" >> "$FAILED_FILE"; }

checkout_src() {
  local sha="$1"
  shift || true
  git -C "$SRC" checkout -q --detach "$sha"
  git -C "$SRC" reset -q --hard "$sha"
  git -C "$SRC" clean -qfd "$@"
}

stage_scripts_into() {
  local dst_dir="$1" name src_script dst_script tmp_script
  mkdir -p "$dst_dir"
  for name in autoupdate.sh autoupdate-docker.sh container-engine.sh install-launchagents.sh; do
    src_script="$SRC/factory/scripts/$name"
    [ -f "$src_script" ] || continue
    dst_script="$dst_dir/$name"
    tmp_script="${dst_script}.tmp.$$"
    cp "$src_script" "$tmp_script"
    chmod 755 "$tmp_script"
    mv -f "$tmp_script" "$dst_script"
  done
}

verify_health_status_json() {
  local status_json="$1" expected_sha="$2"
  [ -z "$expected_sha" ] || printf '%s' "$status_json" | grep -Fq "\"commit\":\"$expected_sha\"" || return 1
  printf '%s' "$status_json" | grep -Fq '"phase":"serving"' || return 1
}

wait_for_health() {
  local attempts="$1" expected_sha="$2" i=1
  while [ "$i" -le "$attempts" ]; do
    mode_check_health "$expected_sha" && return 0
    sleep "$T12_HEALTH_INTERVAL"
    i=$((i + 1))
  done
  return 1
}

if [ "$MODE" = "docker" ]; then
  source "$SCRIPT_DIR/autoupdate-docker.sh"
else
  mode_init() {
    T12_ROOT="${T12_ROOT:-$HOME/t12}"
    T12_HOME="${T12_HOME:-$T12_ROOT/home}"
    T12_UI_ADDR="${T12_UI_ADDR:-127.0.0.1:8790}"
    T12_DOCS_ADDR="${T12_DOCS_ADDR:-127.0.0.1:8791}"
    T12_ADMIN_SOCKET="${T12_ADMIN_SOCKET:-}"
    T12_SERVICE_MANAGER="${T12_SERVICE_MANAGER:-auto}"
    T12_RESTART_CMD="${T12_RESTART_CMD:-}"
    T12_SKIP_MISE_INSTALL="${T12_SKIP_MISE_INSTALL:-0}"
    T12_HEALTH_ATTEMPTS="${T12_HEALTH_ATTEMPTS:-25}"
    if [ "$T12_SERVICE_MANAGER" = "auto" ]; then
      case "$(uname -s)" in
        Darwin) T12_SERVICE_MANAGER="launchd" ;;
        Linux)  T12_SERVICE_MANAGER="systemd" ;;
        *)      T12_SERVICE_MANAGER="none" ;;
      esac
    fi
    if [ "${T12_UPDATE_DOCS+x}" != x ]; then
      case "$T12_SERVICE_MANAGER" in
        systemd) systemctl cat t12-docs >/dev/null 2>&1 && T12_UPDATE_DOCS=1 || T12_UPDATE_DOCS=0 ;;
        launchd) [ -f "$HOME/Library/LaunchAgents/com.t12.ui.plist" ] && [ ! -f "$HOME/Library/LaunchAgents/com.t12.docs.plist" ] && T12_UPDATE_DOCS=0 || T12_UPDATE_DOCS=1 ;;
        *) T12_UPDATE_DOCS=1 ;;
      esac
    fi
    mkdir -p "$T12_ROOT" "$T12_ROOT/releases"
    mkdir -p -m 700 "$T12_HOME"
    chmod 700 "$T12_HOME" 2>/dev/null || true
    T12_ROOT="$(cd "$T12_ROOT" && pwd -P)"
    T12_HOME="$(cd "$T12_HOME" && pwd -P)"
    REQUIRED_TREE_FILE="factory/scripts/autoupdate.sh"
    REQUIRED_TREE_MSG="updater branch"
    sock_args=()
    if [ -n "$T12_ADMIN_SOCKET" ]; then
      sock_args=(--admin-socket "$T12_ADMIN_SOCKET")
    fi
    return 0
  }

  swap_current() {
    local target="$1" tmp="$T12_ROOT/.current.tmp.$$"
    ln -sfn "$target" "$tmp"
    if [ "$(uname -s)" = "Darwin" ]; then
      mv -hf "$tmp" "$T12_ROOT/current"
    else
      mv -Tf "$tmp" "$T12_ROOT/current"
    fi
  }

  ui_ctl() {
    local bin="$1"
    shift
    "$bin" --home "$T12_HOME" ${sock_args[@]+"${sock_args[@]}"} "$@"
  }

  restart_services() {
    local bin_dir="$1" use_shutdown="$2" shutdown_ok=0
    if [ "$use_shutdown" = 1 ] && [ -x "$bin_dir/t12-ui" ]; then
      if ui_ctl "$bin_dir/t12-ui" --shutdown; then
        shutdown_ok=1
      else
        log "graceful --shutdown did not complete cleanly; falling back to service manager restart"
      fi
    fi
    if [ -n "$T12_RESTART_CMD" ]; then
      (eval "$T12_RESTART_CMD") 9>&-
      return 0
    fi
    case "$T12_SERVICE_MANAGER" in
      launchd)
        local domain="gui/$(id -u)"
        [ "$shutdown_ok" = 1 ] || run_unlocked launchctl kickstart -k "$domain/com.t12.ui" </dev/null >/dev/null 2>&1 || true
        [ "$T12_UPDATE_DOCS" = 1 ] && run_unlocked launchctl kickstart -k "$domain/com.t12.docs" </dev/null >/dev/null 2>&1 || true
        ;;
      systemd)
        if [ "$shutdown_ok" != 1 ]; then
          local ui_err=""
          ui_err="$(run_unlocked systemctl restart t12-ui 2>&1)" || log "systemctl restart t12-ui failed: $ui_err"
        fi
        if [ "$T12_UPDATE_DOCS" = 1 ]; then
          local docs_err=""
          docs_err="$(run_unlocked systemctl restart t12-docs 2>&1)" || log "systemctl restart t12-docs failed: $docs_err"
        fi
        ;;
    esac
  }

  mode_read_current() {
    prev_target=""
    if [ -L "$T12_ROOT/current" ] || [ -d "$T12_ROOT/current" ]; then
      prev_target="$(cd "$T12_ROOT/current" 2>/dev/null && pwd -P || true)"
    fi
    current_sha="$(cat "$T12_ROOT/current/commit" 2>/dev/null || true)"
  }

  mode_prepare_engine() { :; }

  mode_needs_build() {
    RELEASE_DIR="$T12_ROOT/releases/$target_sha"
    if [ "$FORCE" = 1 ] || [ ! -f "$RELEASE_DIR/.ready" ]; then
      return 0
    fi
    [ "$T12_UPDATE_DOCS" = 1 ] && [ ! -d "$RELEASE_DIR/docs-out" ]
  }

  mode_build() {
    if [ -n "$prev_target" ] && [ "$RELEASE_DIR" = "$prev_target" ]; then
      RELEASE_DIR="$T12_ROOT/releases/${target_sha}-$(date -u +%Y%m%d%H%M%S)-$$"
    fi
    STAGING="$T12_ROOT/releases/${target_sha}.tmp.$$"
    rm -rf "$STAGING"
    mkdir -p "$STAGING/bin" "$STAGING/scripts"
    log "staging release $target_sha"
    (
      set -euo pipefail
      checkout_src "$target_sha" -e factory/docs-site/node_modules -e factory/internal/ui/web/node_modules
      if command -v mise >/dev/null 2>&1; then
        mise trust "$SRC/mise.toml" >/dev/null
        [ "$T12_SKIP_MISE_INSTALL" = 1 ] || (cd "$SRC" && mise install >/dev/null)
        eval "$(cd "$SRC" && mise env -s bash)"
      fi
      "$SRC/factory/scripts/build-ui.sh"
      build_time="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
      (cd "$SRC/factory" && go build -ldflags "-X main.buildCommit=$target_sha -X main.buildTime=$build_time" -o "$STAGING/bin/" ./cmd/...)
      cp "$SRC/mise.toml" "$STAGING/mise.toml"
      stage_scripts_into "$STAGING/scripts"
      if [ "$T12_UPDATE_SKIP_TESTS" != 1 ]; then
        [ "$(uname -s)" = Darwin ] && run_unlocked t12_ensure_container_engine "$LOG_PREFIX" 0 >/dev/null 2>&1 || true
        if [ "$(uname -s)" = Darwin ] && ! docker info >/dev/null 2>&1; then
          log "docker daemon unavailable on macOS; running unit tests excluding devops/system"
          test_pkgs="$(go -C "$SRC/factory" list ./tests/unit/... | grep -vE '/tests/unit/(devops|system)$')"
          go -C "$SRC/factory" test -short $test_pkgs ./internal/... ./cmd/...
        else
          go -C "$SRC/factory" test -short ./tests/unit/... ./internal/... ./cmd/...
        fi
      fi
      if [ "$T12_UPDATE_DOCS" = 1 ]; then
        rm -rf "$SRC/factory/docs-site/out"
        (cd "$SRC/factory/docs-site" && bun install --frozen-lockfile && bun run build)
        cp -R "$SRC/factory/docs-site/out" "$STAGING/docs-out"
      fi
      printf '%s\n' "$target_sha" > "$STAGING/commit"
      touch "$STAGING/.ready"
    )
    local rc=$?
    [ "$rc" -eq 0 ] || return "$rc"
    rm -rf "$RELEASE_DIR"
    mv "$STAGING" "$RELEASE_DIR"
    STAGING=""
    if command -v mise >/dev/null 2>&1 && [ -f "$RELEASE_DIR/mise.toml" ]; then
      mise trust "$RELEASE_DIR/mise.toml" >/dev/null
    fi
  }

  mode_on_build_fail() {
    rm -rf "$STAGING"
    STAGING=""
    log "build or test failed for $target_sha; keeping current release active"
  }

  mode_stage_only() {
    if [ "$LINK_CURRENT" = 1 ] || [ ! -e "$T12_ROOT/current" ]; then
      swap_current "$RELEASE_DIR"
      log "staged $target_sha and linked current"
    else
      log "staged $target_sha without modifying live current (--stage-only)"
    fi
  }

  mode_prepare_switch() {
    CTL_BIN="$RELEASE_DIR/bin/t12-ui"
    if [ -n "$prev_target" ] && [ -x "$prev_target/bin/t12-ui" ]; then
      CTL_BIN="$prev_target/bin/t12-ui"
    elif [ -x "$T12_ROOT/current/bin/t12-ui" ]; then
      CTL_BIN="$T12_ROOT/current/bin/t12-ui"
    fi
    HEALTH_BIN_DIR="$RELEASE_DIR/bin"
  }

  mode_is_running() { ui_ctl "$CTL_BIN" --status >/dev/null 2>&1; }

  mode_drain() {
    local drain_args=(--drain --hold 45s) rc=0
    [ "$T12_WAIT_PREVIEW" = 1 ] && drain_args+=(--wait-preview)
    drain_out="$(ui_ctl "$CTL_BIN" "${drain_args[@]}" 2>&1)"
    rc=$?
    [ "$rc" -eq 3 ] && { log "factory busy; $target_sha staged and waiting ($drain_out)"; return 3; }
    [ "$rc" -eq 0 ] && return 0
    log "drain failed with exit $rc: $drain_out"
    return 1
  }

  mode_check_activity() { "$RELEASE_DIR/bin/t12-ui" --home "$T12_HOME" --check-activity; }
  mode_snapshot_rollback() { :; }

  mode_activate() {
    swap_current "$RELEASE_DIR"
    restart_services "$(dirname "$CTL_BIN")" "$drained"
  }

  mode_check_health() {
    local expected_sha="$1" status_json
    status_json="$(ui_ctl "$HEALTH_BIN_DIR/t12-ui" --status 2>/dev/null)" || return 1
    verify_health_status_json "$status_json" "$expected_sha" || return 1
    curl -fsS --connect-timeout 3 --max-time 5 "http://${T12_UI_ADDR}/signin" >/dev/null 2>&1 || return 1
    if [ "$T12_UPDATE_DOCS" = 1 ]; then
      curl -fsS --connect-timeout 3 --max-time 5 "http://${T12_DOCS_ADDR}/" >/dev/null 2>&1 || return 1
    fi
  }

  mode_resolve_rollback() {
    RB_LABEL=""
    RB_EXPECTED=""
    if [ -z "$prev_target" ] || [ ! -d "$prev_target" ]; then
      log_err "ERROR: health check failed for $target_sha and no previous release is available for rollback; factory is not serving"
      return 1
    fi
    RB_EXPECTED="$(cat "$prev_target/commit" 2>/dev/null || printf '%s' "$current_sha")"
    RB_LABEL="$RB_EXPECTED"
  }

  mode_activate_rollback() {
    swap_current "$prev_target"
    local rb_bin="$prev_target/bin" rb_drained=0
    [ -x "$rb_bin/t12-ui" ] || rb_bin="$RELEASE_DIR/bin"
    ui_ctl "$rb_bin/t12-ui" --drain --hold 15s >/dev/null 2>&1 && rb_drained=1 || true
    HEALTH_BIN_DIR="$rb_bin"
    restart_services "$rb_bin" "$rb_drained"
  }

  mode_finalize() { log "switched factory to $target_sha"; }

  mode_prune() {
    local current_real tmp_dir tmp_pid kept=0 dir
    current_real="$(cd "$T12_ROOT/current" 2>/dev/null && pwd -P || true)"
    for tmp_dir in "$T12_ROOT/releases"/*.tmp.*; do
      [ -d "$tmp_dir" ] || continue
      tmp_pid="${tmp_dir##*.tmp.}"
      [ -n "$tmp_pid" ] && ! kill -0 "$tmp_pid" 2>/dev/null && rm -rf "$tmp_dir"
    done
    if [ "$T12_KEEP_RELEASES" -gt 0 ] 2>/dev/null; then
      while IFS= read -r dir; do
        dir="${dir%/}"
        [ -f "$dir/.ready" ] || continue
        kept=$((kept + 1))
        [ "$kept" -le "$T12_KEEP_RELEASES" ] && continue
        { [ "$dir" = "$current_real" ] || [ "$dir" = "$prev_target" ]; } && continue
        rm -rf "$dir"
      done < <(ls -1dt "$T12_ROOT/releases"/*/ 2>/dev/null || true)
    fi
  }
fi

mode_init

LOCK_SUFFIX=""
[ "$MODE" = "docker" ] && LOCK_SUFFIX="-docker"
LOCK_FILE="$T12_ROOT/updater${LOCK_SUFFIX}.lock"
LOCK_DIR="$T12_ROOT/updater${LOCK_SUFFIX}.lock.d"
RECOVER_DIR="${LOCK_DIR}.recover"
AHEAD_SKIP_FILE="$T12_ROOT/ahead${LOCK_SUFFIX}-skip"
UNSUPPORTED_SKIP_FILE="$T12_ROOT/unsupported${LOCK_SUFFIX}-skip"
FAILED_FILE="$T12_ROOT/failed${LOCK_SUFFIX}-commits"
FAILED_SKIP_FILE="$T12_ROOT/failed${LOCK_SUFFIX}-skip"

acquire_lock

SRC="$T12_ROOT/src"
if [ ! -e "$SRC/.git" ]; then
  if [ -n "$SEED_FROM" ]; then
    log "seeding checkout in $SRC from $SEED_FROM"
    git clone -q "$SEED_FROM" "$SRC"
    [ -n "$T12_REPO_URL" ] && git -C "$SRC" remote set-url origin "$T12_REPO_URL"
  else
    log "cloning $T12_REPO_URL into $SRC"
    git clone -q "$T12_REPO_URL" "$SRC"
  fi
fi

if [ -n "$SEED_FROM" ]; then
  git -C "$SRC" fetch -q "$SEED_FROM" HEAD
  target_sha="$(git -C "$SRC" rev-parse FETCH_HEAD)"
elif [ -n "$OVERRIDE_REF" ]; then
  if ! target_sha="$(git -C "$SRC" rev-parse --verify "${OVERRIDE_REF}^{commit}" 2>/dev/null)"; then
    git -C "$SRC" fetch -q origin || true
    target_sha="$(git -C "$SRC" rev-parse --verify "${OVERRIDE_REF}^{commit}")"
  fi
else
  git -C "$SRC" fetch -q origin "$T12_UPDATE_BRANCH"
  target_sha="$(git -C "$SRC" rev-parse FETCH_HEAD)"
fi

mode_read_current
[ "$FORCE" = 0 ] && [ -n "$current_sha" ] && [ "$target_sha" = "$current_sha" ] && exit 0

if [ "$FORCE" = 0 ] && [ -n "$current_sha" ] &&
   git -C "$SRC" cat-file -e "${current_sha}^{commit}" 2>/dev/null &&
   git -C "$SRC" merge-base --is-ancestor "$target_sha" "$current_sha" 2>/dev/null; then
  skip_once "$AHEAD_SKIP_FILE" "${current_sha}:${target_sha}" "running commit ${current_sha:0:12} is ahead of target ${target_sha:0:12}; skipping downgrade"
fi
rm -f "$AHEAD_SKIP_FILE"

if [ "$FORCE" = 0 ] && ! git -C "$SRC" cat-file -e "${target_sha}:${REQUIRED_TREE_FILE}" 2>/dev/null; then
  skip_once "$UNSUPPORTED_SKIP_FILE" "${current_sha}:${target_sha}" "target ${target_sha:0:12} does not contain ${REQUIRED_TREE_FILE}; waiting for ${REQUIRED_TREE_MSG} to land on $T12_UPDATE_BRANCH"
fi
rm -f "$UNSUPPORTED_SKIP_FILE"

fail_count=0
[ -f "$FAILED_FILE" ] && fail_count="$(grep -Fxc "$target_sha" "$FAILED_FILE" || true)"
[ "$FORCE" = 0 ] && [ "$fail_count" -ge "$T12_MAX_COMMIT_FAILURES" ] &&
  skip_once "$FAILED_SKIP_FILE" "$target_sha" "target ${target_sha:0:12} failed $fail_count times; skipping until a newer commit lands or --force is passed"
rm -f "$FAILED_SKIP_FILE"

mode_prepare_engine

if mode_needs_build; then
  set +e
  mode_build
  build_rc=$?
  set -e
  if [ "$build_rc" -ne 0 ]; then
    record_failed "$target_sha"
    mode_on_build_fail
    exit 1
  fi
fi

if [ "$STAGE_ONLY" = 1 ]; then
  mode_stage_only
  exit 0
fi

mode_prepare_switch

drained=0
if mode_is_running; then
  set +e
  mode_drain
  drain_rc=$?
  set -e
  case "$drain_rc" in
    0) drained=1 ;;
    3) exit 0 ;;
    2) ;;
    *) exit 1 ;;
  esac
fi

if [ "$drained" = 0 ]; then
  set +e
  mode_check_activity
  act_rc=$?
  set -e
  if [ "$act_rc" -eq 3 ]; then
    log "external CLI command holds active.lock; $target_sha $( [ "$MODE" = docker ] && printf built || printf staged ) and waiting"
    exit 0
  elif [ "$act_rc" -ne 0 ]; then
    log "active.lock check failed with exit $act_rc"
    exit 1
  fi
fi

mode_snapshot_rollback
mode_activate

if ! wait_for_health "$T12_HEALTH_ATTEMPTS" "$target_sha"; then
  log "health check failed for $target_sha; rolling back"
  record_failed "$target_sha"
  mode_resolve_rollback || exit 4
  mode_activate_rollback
  if wait_for_health "$T12_ROLLBACK_HEALTH_ATTEMPTS" "$RB_EXPECTED"; then
    log "rollback to ${RB_LABEL:-previous} recovered health"
    exit 1
  fi
  log_err "ERROR: rollback to ${RB_LABEL:-previous} failed health check; previous version is not serving"
  exit 4
fi

mode_finalize
mode_prune
