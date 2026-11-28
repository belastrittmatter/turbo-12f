#!/usr/bin/env bash

t12_append_standard_paths() {
  local d
  if [ -n "${HOME:-}" ]; then
    for d in "$HOME/.local/bin" "$HOME/.docker/bin"; do
      case ":${PATH:-}:" in
        *":$d:"*) ;;
        *) [ -d "$d" ] && PATH="${PATH:+$PATH:}$d" ;;
      esac
    done
  fi
  for d in /opt/homebrew/bin /usr/local/bin /Applications/Docker.app/Contents/Resources/bin; do
    case ":${PATH:-}:" in
      *":$d:"*) ;;
      *) [ -d "$d" ] && PATH="${PATH:+$PATH:}$d" ;;
    esac
  done
  export PATH
}

t12_default_root() {
  if [ "$(uname -s)" = "Darwin" ] && [ -n "${HOME:-}" ]; then
    printf '%s\n' "${HOME}/t12"
  else
    printf '%s\n' "/var/lib/t12"
  fi
}

t12_colima_dirs() {
  local raw=()
  [ -n "${COLIMA_HOME:-}" ] && raw+=("$COLIMA_HOME")
  if [ -n "${HOME:-}" ]; then
    raw+=("$HOME/.colima")
  fi
  if [ -n "${XDG_CONFIG_HOME:-}" ]; then
    raw+=("$XDG_CONFIG_HOME/colima")
  elif [ -n "${HOME:-}" ]; then
    raw+=("$HOME/.config/colima")
  fi
  local seen=() cand prev dup
  for cand in ${raw[@]+"${raw[@]}"}; do
    while [ "${#cand}" -gt 1 ] && [ "${cand%/}" != "$cand" ]; do
      cand="${cand%/}"
    done
    [ -n "$cand" ] || continue
    dup=0
    for prev in ${seen[@]+"${seen[@]}"}; do
      if [ "$prev" = "$cand" ]; then
        dup=1
        break
      fi
    done
    [ "$dup" = 0 ] || continue
    seen+=("$cand")
    printf '%s\n' "$cand"
  done
}

t12_colima_path() {
  local profile="$1" rel="$2" flag="$3" dir path
  [ -n "$profile" ] || return 1
  while IFS= read -r dir; do
    path="$dir/$profile/$rel"
    if test "$flag" "$path"; then
      printf '%s\n' "$path"
      return 0
    fi
  done < <(t12_colima_dirs)
  return 1
}

t12_colima_config_exists() {
  t12_colima_path "$1" "colima.yaml" -f >/dev/null
}

t12_validate_engine() {
  local engine="${1:-}" log_prefix="${2:-t12}"
  case "$(printf '%s' "$engine" | tr '[:upper:]' '[:lower:]')" in
    ""|auto|docker|colima) return 0 ;;
    *)
      printf '%s: invalid T12_CONTAINER_ENGINE %q (expected auto, docker, or colima)\n' "$log_prefix" "$engine" >&2
      return 2
      ;;
  esac
}

t12_validate_profile() {
  local profile="${1:-}" log_prefix="${2:-t12}"
  [ -n "$profile" ] || return 0
  case "$profile" in
    .|..|-*|*/*|*\\*|*[[:space:]]*)
      printf '%s: invalid T12_COLIMA_PROFILE %q\n' "$log_prefix" "$profile" >&2
      return 2
      ;;
  esac
  return 0
}

t12_docker_info_for_host() {
  local sock="$1"
  (
    export DOCKER_HOST="unix://$sock"
    unset DOCKER_CONTEXT
    docker info >/dev/null 2>&1
  )
}

t12_find_live_colima_socket() {
  local profile="${1:-t12}"
  local dir sock
  while IFS= read -r dir; do
    [ -n "$dir" ] || continue
    sock="$dir/$profile/docker.sock"
    [ -S "$sock" ] || continue
    if t12_docker_info_for_host "$sock"; then
      printf '%s\n' "$sock"
      return 0
    fi
  done < <(t12_colima_dirs)
  return 1
}

t12_colima_is_containerd() {
  local profile="$1" cfg
  [ -n "$profile" ] || return 1
  if t12_find_live_colima_socket "$profile" >/dev/null 2>&1; then
    return 1
  fi
  if cfg="$(t12_colima_path "$profile" "colima.yaml" -f)" &&
     grep -Eq '^[[:space:]]*runtime:[[:space:]]*containerd([[:space:]]|#|$)' "$cfg"; then
    return 0
  fi
  if t12_colima_path "$profile" "containerd.sock" -S >/dev/null &&
     ! t12_colima_path "$profile" "docker.sock" -S >/dev/null; then
    return 0
  fi
  return 1
}

t12_host_is_colima() {
  local host="${1:-}" ctx="${2:-}" dir base
  if [ -n "$host" ]; then
    case "$host" in
      *colima*) return 0 ;;
    esac
    while IFS= read -r dir; do
      base="${dir%/}"
      if [ -n "$base" ]; then
        case "$host" in
          "unix://${base}/"*/docker.sock) return 0 ;;
        esac
      fi
    done < <(t12_colima_dirs)
    return 1
  fi
  case "$ctx" in
    colima|colima-*) return 0 ;;
  esac
  return 1
}

t12_normalize_colima_docker_sock() {
  local log_prefix="${1:-t12}"
  local ds="${DOCKER_SOCK:-}" dir base match=0
  [ -n "$ds" ] || return 0
  if [ "unix://$ds" = "${DOCKER_HOST:-}" ]; then
    match=1
  else
    case "$ds" in
      */.colima/*/docker.sock|*/colima/*/docker.sock) match=1 ;;
      *)
        while IFS= read -r dir; do
          base="${dir%/}"
          if [ -n "$base" ]; then
            case "$ds" in
              "${base}/"*/docker.sock) match=1; break ;;
            esac
          fi
        done < <(t12_colima_dirs)
        ;;
    esac
  fi
  if [ "$match" = 1 ]; then
    printf '%s: DOCKER_SOCK=%s points at the host Colima socket; using /var/run/docker.sock inside the Colima VM\n' \
      "$log_prefix" "$ds" >&2
    export DOCKER_SOCK="/var/run/docker.sock"
  fi
}

t12_activate_colima() {
  local sock="$1" log_prefix="${2:-t12}"
  export DOCKER_HOST="unix://$sock"
  unset DOCKER_CONTEXT
  export T12_ACTIVE_ENGINE="colima"
  export T12_ACTIVE_COLIMA_PROFILE="$(basename "$(dirname "$sock")")"
  t12_normalize_colima_docker_sock "$log_prefix"
}

t12_start_colima_profile() {
  local profile="$1" log_prefix="${2:-t12}"
  if ! command -v colima >/dev/null 2>&1; then
    printf '%s: colima is not installed (install Colima from https://colima.run)\n' "$log_prefix" >&2
    return 1
  fi
  if t12_colima_config_exists "$profile"; then
    colima start "$profile" || return 1
  elif [ "$(uname -s)" = "Darwin" ]; then
    colima start "$profile" --runtime docker --vm-type vz --mount-type virtiofs \
      --cpu 4 --memory 6 --disk 60 --mount "$HOME:w" --mount /private/var/folders:w || return 1
  else
    colima start "$profile" --runtime docker || return 1
  fi
  local sock
  if sock="$(t12_find_live_colima_socket "$profile")"; then
    t12_activate_colima "$sock" "$log_prefix"
    return 0
  fi
  if t12_colima_is_containerd "$profile"; then
    printf '%s: Colima profile %q is using containerd without a Docker socket; recreate it with: colima delete %s && colima start %s --runtime docker (or set T12_COLIMA_PROFILE=t12)\n' \
      "$log_prefix" "$profile" "$profile" "$profile" >&2
    return 1
  fi
  printf '%s: started Colima profile %q, but no answering Docker socket was found\n' "$log_prefix" "$profile" >&2
  return 1
}

t12_ensure_colima() {
  local log_prefix="$1" profile="$2" autostart="$3" mode="$4"
  local target="${profile:-t12}"
  local sock
  if sock="$(t12_find_live_colima_socket "$target")"; then
    t12_activate_colima "$sock" "$log_prefix"
    return 0
  fi
  if t12_colima_is_containerd "$target"; then
    printf '%s: Colima profile %q is using containerd without a Docker socket; recreate it with: colima delete %s && colima start %s --runtime docker (or set T12_COLIMA_PROFILE=t12)\n' \
      "$log_prefix" "$target" "$target" "$target" >&2
    return 1
  fi
  if [ "$autostart" = 1 ] && { [ "$mode" != "auto" ] || command -v colima >/dev/null 2>&1; }; then
    t12_start_colima_profile "$target" "$log_prefix"
    return $?
  fi
  if [ "$mode" = "colima" ]; then
    printf '%s: Colima profile '\''%s'\'' is not running\n' "$log_prefix" "$target" >&2
  else
    printf '%s: container daemon is unreachable; start Docker Desktop or Colima (colima start %s --runtime docker)\n' \
      "$log_prefix" "$target" >&2
  fi
  return 1
}

t12_ensure_container_engine() {
  local log_prefix="${1:-t12}"
  local allow_autostart="${2:-1}"

  t12_append_standard_paths
  unset T12_ACTIVE_ENGINE T12_ACTIVE_COLIMA_PROFILE

  local engine="${T12_CONTAINER_ENGINE:-auto}"
  t12_validate_engine "$engine" "$log_prefix" || return $?
  engine="$(printf '%s' "$engine" | tr '[:upper:]' '[:lower:]')"

  local profile="${T12_COLIMA_PROFILE:-}"
  t12_validate_profile "$profile" "$log_prefix" || return $?

  if ! command -v docker >/dev/null 2>&1; then
    printf '%s: docker CLI is not on PATH; install docker CLI and start Docker Desktop or Colima\n' "$log_prefix" >&2
    return 1
  fi

  local autostart=0
  if [ "$allow_autostart" != 0 ] && [ "${T12_COLIMA_AUTOSTART:-}" != 0 ]; then
    if [ "$(uname -s)" = "Darwin" ] || [ "${T12_COLIMA_AUTOSTART:-}" = 1 ]; then
      autostart=1
    fi
  fi

  if [ -n "${DOCKER_HOST:-}" ]; then
    if ! ( unset DOCKER_CONTEXT; docker info >/dev/null 2>&1 ); then
      printf '%s: Docker daemon at DOCKER_HOST=%s is unreachable\n' "$log_prefix" "$DOCKER_HOST" >&2
      return 1
    fi
    unset DOCKER_CONTEXT
    if t12_host_is_colima "$DOCKER_HOST" ""; then
      export T12_ACTIVE_ENGINE="colima"
      case "$DOCKER_HOST" in
        unix://*/docker.sock)
          export T12_ACTIVE_COLIMA_PROFILE="$(basename "$(dirname "${DOCKER_HOST#unix://}")")"
          ;;
      esac
      t12_normalize_colima_docker_sock "$log_prefix"
    else
      export T12_ACTIVE_ENGINE="docker"
    fi
    return 0
  fi

  case "$engine" in
    docker)
      if docker info >/dev/null 2>&1; then
        export T12_ACTIVE_ENGINE="docker"
        return 0
      fi
      printf '%s: Docker daemon is unreachable (T12_CONTAINER_ENGINE=docker)\n' "$log_prefix" >&2
      return 1
      ;;
    colima)
      t12_ensure_colima "$log_prefix" "$profile" "$autostart" "colima"
      return $?
      ;;
    auto)
      if docker info >/dev/null 2>&1; then
        local ctx=""
        ctx="$(docker context show 2>/dev/null || true)"
        if t12_host_is_colima "" "$ctx"; then
          export T12_ACTIVE_ENGINE="colima"
          if [ "$ctx" = "colima" ]; then
            export T12_ACTIVE_COLIMA_PROFILE="default"
          else
            export T12_ACTIVE_COLIMA_PROFILE="${ctx#colima-}"
          fi
          t12_normalize_colima_docker_sock "$log_prefix"
        else
          export T12_ACTIVE_ENGINE="docker"
        fi
        return 0
      fi
      t12_ensure_colima "$log_prefix" "$profile" "$autostart" "auto"
      return $?
      ;;
  esac
}

t12_detect_compose_cmd() {
  local log_prefix="${1:-container-engine}"
  T12_COMPOSE_CMD=()
  if docker compose version >/dev/null 2>&1; then
    T12_COMPOSE_CMD=(docker compose)
    return 0
  fi
  if command -v docker-compose >/dev/null 2>&1; then
    T12_COMPOSE_CMD=(docker-compose)
    return 0
  fi
  printf '%s: neither '\''docker compose'\'' nor '\''docker-compose'\'' is available\n' "$log_prefix" >&2
  return 1
}
