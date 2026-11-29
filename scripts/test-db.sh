#!/usr/bin/env bash
# A throwaway local PostgreSQL for the database tests, reached through cmd/t12-neon-local (a shim that speaks Neon's
# SQL-over-HTTP protocol). Neon is never involved and DATABASE_URL is never read or exported.
#
#   scripts/test-db.sh start    create the cluster (first time), start Postgres and the shim, print the exports
#   scripts/test-db.sh stop     stop the shim and Postgres (the data stays)
#   scripts/test-db.sh status   what runs where; exit 0 only when both run
#   scripts/test-db.sh env      print the exports only (eval "$(scripts/test-db.sh env)")
#   scripts/test-db.sh destroy  stop, then delete the cluster
#
# Everything lives under ${XDG_DATA_HOME:-~/.local/share}/t12/pg (override: T12_TEST_PG_HOME), owned by you:
# data/ the cluster (trust on the unix socket, scram-sha-256 on 127.0.0.1), sock/ the socket, bin/ the shim,
# *.log. The cluster runs with fsync off: it is disposable and fast, not durable.
#
# Environment: T12_TEST_PG_PORT (default 54328, Postgres on 127.0.0.1 and the socket),
#              T12_TEST_SHIM_PORT (default 54329, the HTTP shim on 127.0.0.1).
# Needs: initdb, pg_ctl, psql (the `postgresql` package; on Debian/Ubuntu they sit in /usr/lib/postgresql/N/bin and
# are found there), go, curl.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
home="${T12_TEST_PG_HOME:-${XDG_DATA_HOME:-$HOME/.local/share}/t12/pg}"
pg_port="${T12_TEST_PG_PORT:-54328}"
shim_port="${T12_TEST_SHIM_PORT:-54329}"
data="$home/data"
bin="$home/bin"
pg_user=t12
pg_password=t12test
db_name=t12_test

say() { printf '%s\n' "$*" >&2; }
die() { printf 'test-db: %s\n' "$*" >&2; exit 1; }

[ "$(id -u)" != 0 ] || die "PostgreSQL refuses to run as root; run this as your own user"

# A unix socket path must fit in ~100 bytes; fall back to the runtime dir when the data home is deeply nested.
sock="$home/sock"
if [ "${#sock}" -gt 80 ]; then
  sock="${XDG_RUNTIME_DIR:-/tmp}/t12-pg-$(id -u)"
fi

find_pg_bin() {
  local dir
  if command -v initdb >/dev/null 2>&1; then
    dirname "$(command -v initdb)"
    return
  fi
  if command -v pg_config >/dev/null 2>&1 && dir="$(pg_config --bindir 2>/dev/null)" && [ -x "$dir/initdb" ]; then
    printf '%s\n' "$dir"
    return
  fi
  for dir in $(ls -d /usr/lib/postgresql/*/bin /opt/homebrew/opt/postgresql@*/bin /usr/local/opt/postgresql@*/bin 2>/dev/null | sort -rV); do
    if [ -x "$dir/initdb" ]; then
      printf '%s\n' "$dir"
      return
    fi
  done
  return 1
}

pgbin="$(find_pg_bin)" || die "PostgreSQL server binaries not found. Install them (Arch: sudo pacman -S postgresql; Debian/Ubuntu: sudo apt install postgresql; macOS: brew install postgresql@17) so initdb, pg_ctl and psql exist, then rerun."
for tool in pg_ctl psql; do
  [ -x "$pgbin/$tool" ] || die "$pgbin/$tool is missing; install the PostgreSQL client package"
done

pg_running() { "$pgbin/pg_ctl" -D "$data" status >/dev/null 2>&1; }

psql_admin() {
  "$pgbin/psql" -X -q -h "$sock" -p "$pg_port" -U "$pg_user" -v ON_ERROR_STOP=1 "$@"
}

shim_pidfile="$home/shim.pid"
shim_pid() {
  local pid
  [ -f "$shim_pidfile" ] || return 1
  pid="$(cat "$shim_pidfile")"
  if kill -0 "$pid" 2>/dev/null && ps -p "$pid" -o args= 2>/dev/null | grep -q t12-neon-local; then
    printf '%s\n' "$pid"
    return 0
  fi
  return 1
}

shim_url="http://127.0.0.1:$shim_port"
db_url="postgres://$pg_user:$pg_password@127.0.0.1:$pg_port/$db_name"

print_env() {
  printf "export T12_TEST_DATABASE_URL='%s'\n" "$db_url"
  printf "export T12_DB_ENDPOINT='%s/sql'\n" "$shim_url"
}

init_cluster() {
  [ -f "$data/PG_VERSION" ] && return 0
  say "test-db: creating the cluster in $data"
  mkdir -p "$home" "$sock"
  chmod 700 "$home" "$sock"
  local pwfile locale_args=(--no-locale)
  pwfile="$(mktemp "$home/pw.XXXXXX")"
  printf '%s\n' "$pg_password" >"$pwfile"
  # Neon's default collation is C.UTF-8; use it when the OS has it so ORDER BY text agrees.
  if locale -a 2>/dev/null | grep -qix 'c\.utf-\?8'; then locale_args=(--locale=C.UTF-8); fi
  if ! "$pgbin/initdb" -D "$data" -U "$pg_user" --pwfile="$pwfile" -E UTF8 "${locale_args[@]}" \
    --auth-local=trust --auth-host=scram-sha-256 >"$home/initdb.log" 2>&1; then
    rm -f "$pwfile"
    rm -rf "$data"
    cat "$home/initdb.log" >&2
    die "initdb failed (log above)"
  fi
  rm -f "$pwfile"
}

start_pg() {
  if pg_running; then
    return 0
  fi
  mkdir -p "$sock"
  chmod 700 "$sock"
  say "test-db: starting PostgreSQL on 127.0.0.1:$pg_port and $sock"
  # The settings are flags, not postgresql.conf lines, so a different port or socket folder takes effect on the
  # next start. fsync off: the cluster is disposable.
  if ! "$pgbin/pg_ctl" -D "$data" -l "$home/postgres.log" -w -t 60 start -o "-c listen_addresses=127.0.0.1 -p $pg_port -c unix_socket_directories=$sock -c unix_socket_permissions=0700 -c fsync=off -c synchronous_commit=off -c full_page_writes=off -c max_connections=100 -c timezone=UTC -c log_timezone=UTC" >/dev/null; then
    tail -n 20 "$home/postgres.log" >&2 || true
    die "PostgreSQL did not start (log: $home/postgres.log)"
  fi
}

create_db() {
  if [ "$(psql_admin -d postgres -tAc "SELECT 1 FROM pg_database WHERE datname = '$db_name'")" != 1 ]; then
    say "test-db: creating database $db_name"
    psql_admin -d postgres -c "CREATE DATABASE $db_name" >/dev/null
  fi
}

build_shim() {
  mkdir -p "$bin"
  local exe="$bin/t12-neon-local"
  if [ -x "$exe" ] && [ -z "$(find "$root/cmd/t12-neon-local" "$root/internal/db/neonlocal" "$root/internal/db/pgwire" -name '*.go' -newer "$exe" -print -quit)" ]; then
    return 0
  fi
  say "test-db: building the shim"
  (cd "$root" && go build -buildvcs=false -o "$exe" ./cmd/t12-neon-local) || die "go build ./cmd/t12-neon-local failed"
}

start_shim() {
  if shim_pid >/dev/null; then
    return 0
  fi
  if curl -fsS -o /dev/null "$shim_url/healthz" 2>/dev/null; then
    die "port $shim_port already answers, but not as this script's shim; set T12_TEST_SHIM_PORT to a free port"
  fi
  build_shim
  say "test-db: starting the shim on $shim_url"
  nohup setsid "$bin/t12-neon-local" -listen "127.0.0.1:$shim_port" -pg-socket "$sock" -pg-port "$pg_port" \
    >"$home/shim.log" 2>&1 </dev/null &
  echo $! >"$shim_pidfile"
  local i
  for i in $(seq 1 100); do
    if curl -fsS -o /dev/null "$shim_url/healthz" 2>/dev/null; then return 0; fi
    kill -0 "$(cat "$shim_pidfile")" 2>/dev/null || break
    sleep 0.1
  done
  cat "$home/shim.log" >&2 || true
  rm -f "$shim_pidfile"
  die "the shim did not come up (log: $home/shim.log)"
}

check_through_shim() {
  local out
  out="$(curl -sS -X POST "$shim_url/sql" -H "Neon-Connection-String: $db_url" -H 'Content-Type: application/json' \
    -d '{"query":"select 1 as ok"}')" || die "the shim does not answer"
  case "$out" in
    *'"rows":[{"ok":1}]'* | *'"rows":[["1"]]'* | *'"rows":[[1]]'*) ;;
    *) die "the shim could not reach $db_name: $out" ;;
  esac
}

stop_shim() {
  local pid
  if pid="$(shim_pid)"; then
    say "test-db: stopping the shim (pid $pid)"
    kill "$pid" 2>/dev/null || true
    local i
    for i in $(seq 1 50); do
      kill -0 "$pid" 2>/dev/null || break
      sleep 0.1
    done
    kill -9 "$pid" 2>/dev/null || true
  fi
  rm -f "$shim_pidfile"
}

stop_pg() {
  if [ -f "$data/PG_VERSION" ] && pg_running; then
    say "test-db: stopping PostgreSQL"
    "$pgbin/pg_ctl" -D "$data" -m fast -w -t 60 stop >/dev/null
  fi
}

lock="$home.lock"
locked=0
unlock() { if [ "$locked" = 1 ]; then rmdir "$lock" 2>/dev/null || true; fi; }
trap unlock EXIT
take_lock() {
  mkdir -p "$(dirname "$home")"
  local i
  for i in $(seq 1 300); do
    if mkdir "$lock" 2>/dev/null; then
      locked=1
      return 0
    fi
    sleep 0.1
  done
  die "another test-db.sh run holds $lock; remove it if no run is active"
}

case "${1:-}" in
start)
  take_lock
  init_cluster
  start_pg
  create_db
  start_shim
  check_through_shim
  say "test-db: ready. Export these (eval \"\$(scripts/test-db.sh env)\") and run: go test ./internal/db/..."
  print_env
  ;;
env)
  print_env
  ;;
stop)
  take_lock
  stop_shim
  stop_pg
  ;;
status)
  ok=0
  if [ -f "$data/PG_VERSION" ] && pg_running; then
    say "postgres: running (127.0.0.1:$pg_port, socket $sock, data $data)"
  else
    say "postgres: stopped"
    ok=3
  fi
  if pid="$(shim_pid)"; then
    say "shim:     running (pid $pid, $shim_url/sql)"
  else
    say "shim:     stopped"
    ok=3
  fi
  exit "$ok"
  ;;
destroy)
  take_lock
  stop_shim
  stop_pg
  if [ -f "$data/PG_VERSION" ]; then
    say "test-db: deleting $data"
    rm -rf "$data"
  fi
  ;;
*)
  sed -n '2,20p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//' >&2
  exit 2
  ;;
esac
