#!/usr/bin/env bash
# Keep an old factory database on this machine, so reading it never spends a live Neon database's transfer quota.
#
#   scripts/neon-archive.sh dump NAME ENVFILE   copy the database named in ENVFILE (PROD_DATABASE_URL_UNPOOLED=...) to
#                                               $T12_ARCHIVE_DIR/NAME-<UTC date>.dump. Costs that database's transfer
#                                               once (about its data size); it only reads.
#   scripts/neon-archive.sh load DUMP           restore DUMP into the local test Postgres (scripts/test-db.sh) as the
#                                               database t12_archive_<name>, replacing an earlier load of the same name.
#   scripts/neon-archive.sh serve NAME [PORT]   run the factory UI on that local copy (default port 8790); sign in
#                                               with the accounts the old database had.
#
# T12_ARCHIVE_DIR defaults to ${XDG_DATA_HOME:-~/.local/share}/t12/archive.
set -euo pipefail

dir="${T12_ARCHIVE_DIR:-${XDG_DATA_HOME:-$HOME/.local/share}/t12/archive}"
root="$(cd "$(dirname "$0")/.." && pwd)"
pg_port="${T12_TEST_PG_PORT:-54328}"
shim_port="${T12_TEST_SHIM_PORT:-54329}"
local_url() { echo "postgres://t12:t12test@127.0.0.1:$pg_port/$1"; }

usage() { sed -n '2,13p' "$0" | sed 's/^# \{0,1\}//'; exit 2; }

valid_name() { [[ "$1" =~ ^[a-z0-9_]+$ ]] || { echo "name must be lowercase letters, digits or _: $1" >&2; exit 2; }; }

cmd="${1:-}"
case "$cmd" in
dump)
  [ $# -eq 3 ] || usage
  name="$2" env_file="$3"
  valid_name "$name"
  url="$(sed -n "s/^PROD_DATABASE_URL_UNPOOLED='\(.*\)'$/\1/p" "$env_file")"
  [ -n "$url" ] || { echo "no PROD_DATABASE_URL_UNPOOLED in $env_file" >&2; exit 1; }
  mkdir -p "$dir" && chmod 700 "$dir"
  out="$dir/$name-$(date -u +%Y%m%d).dump"
  umask 077
  # -Fc compresses on this machine; the wire carries the rows once. No owners or grants: the copy is for reading.
  pg_dump --format=custom --no-owner --no-acl --file="$out.part" "$url"
  mv "$out.part" "$out"
  echo "$out $(du -h "$out" | cut -f1)"
  ;;
load)
  [ $# -eq 2 ] || usage
  dump="$2"
  name="$(basename "$dump" .dump)"
  name="${name%-*}"
  valid_name "$name"
  db="t12_archive_$name"
  "$root/scripts/test-db.sh" start >/dev/null
  psql -q "$(local_url postgres)" -c "DROP DATABASE IF EXISTS $db WITH (FORCE)" -c "CREATE DATABASE $db"
  pg_restore --no-owner --no-acl --exit-on-error --dbname="$(local_url "$db")" "$dump"
  psql -qAt "$(local_url "$db")" -c "SELECT 'conversations: ' || count(*) FROM conversations"
  echo "loaded $dump into $db; view it: $0 serve $name"
  ;;
serve)
  [ $# -ge 2 ] || usage
  name="$2" port="${3:-8790}"
  valid_name "$name"
  "$root/scripts/test-db.sh" start >/dev/null
  bin="$(mktemp -d)" home="$dir/home-$name"
  trap 'rm -rf "$bin"' EXIT
  mkdir -p "$home"
  (cd "$root" && go build -o "$bin/t12-ui" ./cmd/t12-ui && go build -o "$bin/t12" ./cmd/t12)
  run() {
    env -i HOME="$HOME" PATH="$PATH" DATABASE_URL="$(local_url "t12_archive_$name")" \
      T12_DB_ENDPOINT="http://127.0.0.1:$shim_port/sql" T12_HOME="$home" "$bin/t12-ui" --home "$home" "$@"
  }
  run --bootstrap
  echo "archive $name on http://127.0.0.1:$port"
  run --addr "127.0.0.1:$port"
  ;;
*) usage ;;
esac
