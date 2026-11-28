#!/usr/bin/env bash
if [ "${BASH_SOURCE[0]:-$0}" = "$0" ]; then
  set -euo pipefail

  SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
  TARGET="$SCRIPT_DIR/autoupdate.sh"
  if [ ! -f "$TARGET" ] && [ "$(basename "$SCRIPT_DIR")" = "scripts" ]; then
    root="$(dirname "$SCRIPT_DIR")"
    verified_sha="$(cat "$root/current-docker-commit" 2>/dev/null || true)"
    if [ -n "$verified_sha" ] && [ -e "$root/src/.git" ] &&
       git -C "$root/src" cat-file -e "${verified_sha}:factory/scripts/autoupdate.sh" 2>/dev/null; then
      tmp_target="${TARGET}.tmp.$$"
      if git -C "$root/src" show "${verified_sha}:factory/scripts/autoupdate.sh" > "$tmp_target" 2>/dev/null; then
        chmod 755 "$tmp_target"
        mv -f "$tmp_target" "$TARGET"
      else
        rm -f "$tmp_target" 2>/dev/null || true
      fi
    fi
  fi
  if [ ! -f "$TARGET" ]; then
    echo "autoupdate-docker: expected $TARGET alongside $0" >&2
    exit 2
  fi
  exec bash "$TARGET" --docker "$@"
fi

mode_init() {
  T12_ROOT="${T12_ROOT:-$default_root}"
  case "$T12_ROOT" in
    /*) ;;
    *) echo "${LOG_PREFIX}: T12_ROOT must be an absolute path, got '$T12_ROOT'" >&2; exit 2 ;;
  esac
  T12_HOME="${T12_HOME:-$T12_ROOT/home}"
  T12_UPDATE_DOCS="${T12_UPDATE_DOCS:-1}"
  T12_HEALTH_ATTEMPTS="${T12_HEALTH_ATTEMPTS:-30}"
  T12_COMPOSE_PROJECT="${T12_COMPOSE_PROJECT:-t12}"
  T12_COMPOSE_FILE="${T12_COMPOSE_FILE:-}"
  T12_COMPOSE_OVERRIDE="${T12_COMPOSE_OVERRIDE:-}"
  T12_COMPOSE_ENV_FILE="${T12_COMPOSE_ENV_FILE:-}"
  export T12_COMPOSE_PROJECT T12_HOME T12_WAIT_PREVIEW
  if [ -n "${T12_COLIMA_AUTOSTART+x}" ]; then
    export T12_COLIMA_AUTOSTART
  fi
  mkdir -p "$T12_ROOT" "$T12_ROOT/cache/osv"
  mkdir -p -m 700 "$T12_HOME" "$T12_ROOT/tmp"
  chmod 700 "$T12_HOME" "$T12_ROOT/tmp" 2>/dev/null || true
  T12_ROOT="$(cd "$T12_ROOT" && pwd -P)"
  T12_HOME="$(cd "$T12_HOME" && pwd -P)"
  export T12_ROOT T12_HOME
  REQUIRED_TREE_FILE="factory/container/factory.Dockerfile"
  REQUIRED_TREE_MSG="container branch"
}

compose() {
  local compose_file="${T12_COMPOSE_FILE:-$SRC/factory/docker-compose.yml}"
  local args=(-p "$T12_COMPOSE_PROJECT" -f "$compose_file")
  if [ -n "$T12_COMPOSE_OVERRIDE" ]; then
    local compose_override="$T12_COMPOSE_OVERRIDE"
    if [ ! -f "$compose_override" ] && [ -f "$SRC/$T12_COMPOSE_OVERRIDE" ]; then
      compose_override="$SRC/$T12_COMPOSE_OVERRIDE"
    fi
    args+=(-f "$compose_override")
  fi
  if [ -n "$T12_COMPOSE_ENV_FILE" ]; then
    args+=(--env-file "$T12_COMPOSE_ENV_FILE")
  fi
  "${T12_COMPOSE_CMD[@]}" "${args[@]}" "$@"
}

recreate_services() {
  local tag="$1"
  docker tag "t12-factory:$tag" "t12-factory:current"
  local services=(factory)
  if [ "$T12_UPDATE_DOCS" = 1 ] && docker image inspect "t12-docs:$tag" >/dev/null 2>&1; then
    docker tag "t12-docs:$tag" "t12-docs:current"
    services+=(docs)
  fi
  local no_deps=()
  if ! compose config --services 2>/dev/null | grep -qx 'tailscale'; then
    no_deps=(--no-deps)
  else
    local ts_cid=""
    ts_cid="$(compose ps -q tailscale 2>/dev/null || true)"
    if [ -n "$ts_cid" ] && [ "$(docker inspect -f '{{.State.Running}}' "$ts_cid" 2>/dev/null || echo false)" = "true" ]; then
      no_deps=(--no-deps)
    fi
  fi
  ( export T12_IMAGE_TAG=current; run_unlocked compose up -d ${no_deps[@]+"${no_deps[@]}"} --force-recreate "${services[@]}" )
}

mode_read_current() {
  current_sha="$(cat "$T12_ROOT/current-docker-commit" 2>/dev/null || true)"
}

mode_prepare_engine() {
  run_unlocked t12_ensure_container_engine "$LOG_PREFIX" 1
  if [ "$STAGE_ONLY" = 0 ]; then
    t12_detect_compose_cmd "$LOG_PREFIX"
  fi
}

mode_needs_build() {
  if [ "$FORCE" = 1 ] || ! docker image inspect "t12-factory:$target_sha" >/dev/null 2>&1; then
    return 0
  fi
  [ "$T12_UPDATE_DOCS" = 1 ] && ! docker image inspect "t12-docs:$target_sha" >/dev/null 2>&1
}

mode_build() {
  log "building container release $target_sha"
  (
    set -euo pipefail
    checkout_src "$target_sha" -e factory/.env
    build_time="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
    if [ "$T12_UPDATE_SKIP_TESTS" != 1 ]; then
      docker build -f "$SRC/factory/container/factory.Dockerfile" --target go-test "$SRC"
    fi
    docker build -f "$SRC/factory/container/factory.Dockerfile" --target factory \
      --build-arg "BUILD_COMMIT=$target_sha" --build-arg "BUILD_TIME=$build_time" \
      -t "t12-factory:$target_sha" "$SRC"
    if [ "$T12_UPDATE_DOCS" = 1 ]; then
      docker build -f "$SRC/factory/container/factory.Dockerfile" --target docs -t "t12-docs:$target_sha" "$SRC"
    fi
  )
}

mode_on_build_fail() {
  if [ -n "$current_sha" ] && git -C "$SRC" cat-file -e "${current_sha}^{commit}" 2>/dev/null; then
    checkout_src "$current_sha" -e factory/.env || true
  fi
  log "container build or tests failed for $target_sha; keeping current release active"
}

mode_stage_only() {
  if [ "$LINK_CURRENT" = 1 ] || ! docker image inspect "t12-factory:current" >/dev/null 2>&1; then
    checkout_src "$target_sha" -e factory/.env
    docker tag "t12-factory:$target_sha" "t12-factory:current"
    if [ "$T12_UPDATE_DOCS" = 1 ] && docker image inspect "t12-docs:$target_sha" >/dev/null 2>&1; then
      docker tag "t12-docs:$target_sha" "t12-docs:current"
    fi
    stage_scripts_into "$T12_ROOT/scripts"
    printf '%s\n' "$target_sha" > "$T12_ROOT/current-docker-commit"
    log "tagged $target_sha as current (--stage-only)"
  else
    log "built $target_sha without modifying live :current (--stage-only)"
  fi
}

mode_prepare_switch() {
  checkout_src "$target_sha" -e factory/.env
  factory_cid="$(compose ps -q factory 2>/dev/null || true)"
  factory_running=0
  if [ -n "$factory_cid" ] && [ "$(docker inspect -f '{{.State.Running}}' "$factory_cid" 2>/dev/null || echo false)" = "true" ]; then
    factory_running=1
  fi
}

mode_is_running() {
  [ "$factory_running" = 1 ]
}

mode_drain() {
  local drain_args=(/usr/local/bin/t12-ui --drain --hold 45s) rc=0
  if [ "$T12_WAIT_PREVIEW" = 1 ]; then
    drain_args+=(--wait-preview)
  fi
  drain_out="$(compose exec -T factory "${drain_args[@]}" 2>&1)"
  rc=$?
  if [ "$rc" -eq 3 ]; then
    log "factory container busy; $target_sha built and waiting ($drain_out)"
    return 3
  fi
  if [ "$rc" -eq 0 ]; then
    return 0
  fi
  if compose exec -T factory /usr/local/bin/t12-ui --status >/dev/null 2>&1; then
    log "drain failed with exit $rc: $drain_out"
    return 1
  fi
  log "running factory container did not answer --status; checking active.lock"
  return 2
}

mode_check_activity() {
  if [ "$factory_running" = 1 ]; then
    compose exec -T factory /usr/local/bin/t12-ui --check-activity
  else
    docker run --rm -v "$T12_HOME:$T12_HOME" --entrypoint /usr/local/bin/t12-ui \
      "t12-factory:$target_sha" --home "$T12_HOME" --check-activity
  fi
}

mode_snapshot_rollback() {
  local rollback_factory_img="" rollback_docs_img="" docs_cid=""
  if [ -n "$factory_cid" ]; then
    rollback_factory_img="$(docker inspect -f '{{.Image}}' "$factory_cid" 2>/dev/null || true)"
  elif docker image inspect "t12-factory:current" >/dev/null 2>&1; then
    rollback_factory_img="t12-factory:current"
  fi
  docs_cid="$(compose ps -q docs 2>/dev/null || true)"
  if [ -n "$docs_cid" ]; then
    rollback_docs_img="$(docker inspect -f '{{.Image}}' "$docs_cid" 2>/dev/null || true)"
  elif docker image inspect "t12-docs:current" >/dev/null 2>&1; then
    rollback_docs_img="t12-docs:current"
  fi
  if [ -n "$rollback_factory_img" ]; then
    docker tag "$rollback_factory_img" "t12-factory:rollback"
  fi
  if [ -n "$rollback_docs_img" ]; then
    docker tag "$rollback_docs_img" "t12-docs:rollback"
  fi
}

mode_activate() {
  recreate_services "$target_sha"
}

mode_check_health() {
  local expected_sha="$1" status_json ui_addr ui_port docs_cid_now
  status_json="$(compose exec -T factory /usr/local/bin/t12-ui --status 2>/dev/null)" || return 1
  verify_health_status_json "$status_json" "$expected_sha" || return 1
  ui_addr="$(compose exec -T factory sh -c 'printf %s "${T12_UI_ADDR:-127.0.0.1:8790}"' 2>/dev/null || echo 127.0.0.1:8790)"
  ui_port="${ui_addr##*:}"
  compose exec -T factory curl -fsS --connect-timeout 3 --max-time 5 "http://127.0.0.1:${ui_port}/signin" >/dev/null 2>&1 || return 1
  if [ "$T12_UPDATE_DOCS" = 1 ]; then
    docs_cid_now="$(compose ps -q docs 2>/dev/null || true)"
    [ -z "$docs_cid_now" ] || compose exec -T docs wget -q -T 5 -O /dev/null "http://127.0.0.1:8791/" >/dev/null 2>&1 || return 1
  fi
}

mode_resolve_rollback() {
  RB_TAG=""
  RB_LABEL=""
  RB_EXPECTED=""
  if [ -n "$current_sha" ] && docker image inspect "t12-factory:$current_sha" >/dev/null 2>&1; then
    RB_TAG="$current_sha"
    RB_LABEL="$current_sha"
    RB_EXPECTED="$current_sha"
  elif docker image inspect "t12-factory:rollback" >/dev/null 2>&1; then
    RB_TAG="rollback"
    RB_LABEL="rollback"
  else
    log_err "ERROR: health check failed for $target_sha and no previous image is available for rollback; factory is not serving"
    return 1
  fi
  if [ -n "$current_sha" ] && git -C "$SRC" cat-file -e "${current_sha}^{commit}" 2>/dev/null; then
    checkout_src "$current_sha" -e factory/.env || true
  fi
}

mode_activate_rollback() {
  compose exec -T factory /usr/local/bin/t12-ui --drain --hold 15s >/dev/null 2>&1 || true
  recreate_services "$RB_TAG"
}

mode_finalize() {
  stage_scripts_into "$T12_ROOT/scripts"
  printf '%s\n' "$target_sha" > "$T12_ROOT/current-docker-commit"
  log "switched container stack to $target_sha"
}

mode_prune() {
  [ "$T12_KEEP_RELEASES" -gt 0 ] 2>/dev/null || return 0
  local kept=0 ref tag
  for ref in $(docker images --format '{{.Repository}}:{{.Tag}}' t12-factory | grep -E '^t12-factory:[0-9a-f]{40}$' || true); do
    tag="${ref#t12-factory:}"
    kept=$((kept + 1))
    { [ "$kept" -le "$T12_KEEP_RELEASES" ] || [ "$tag" = "$target_sha" ] || [ "$tag" = "$current_sha" ]; } && continue
    docker rmi "t12-factory:$tag" >/dev/null 2>&1 || true
    docker rmi "t12-docs:$tag" >/dev/null 2>&1 || true
  done
}
