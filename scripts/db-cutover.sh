#!/usr/bin/env bash
# Move the factory's database to a fresh one (a new Neon project, or any Postgres) in one command, then prove the copy.
#
#   scripts/db-cutover.sh --from REF --to REF [--yes] [--keep-usage]
#   scripts/db-cutover.sh --from REF --to REF --verify-only
#
# REF says where a connection string lives, so this script's own command line and output never hold it:
#   env:NAME          the environment variable NAME
#   file:PATH:KEY     the line KEY=value (value may be single or double quoted) of the env file PATH,
#                     e.g. file:$HOME/.config/t12/prod-db4.env:PROD_DATABASE_URL_UNPOOLED
# Use the UNPOOLED (direct) connection string of both databases: pg_dump and pg_restore do not work through the pooler.
#
# What it does, in order:
#   1. checks both databases answer, that they are two different databases, and that the target is empty
#      (it never writes into a database that already has tables);
#   2. pg_dump of the source into a private temporary file (consistent snapshot; costs the source its data size in
#      network transfer once; a Neon free project with its files in R2 is a few tens of MB);
#   3. pg_restore into the target, stopping at the first error;
#   4. empties db_usage in the target (--keep-usage keeps it): Neon's 5 GB allowance is per project, so the new
#      project's month starts at zero, and the Usage page counts from the rows of db_usage;
#   5. verifies: the row count of every table, the sequence positions and the schema version, source against target.
#      Any difference exits 1 and names the table. If the source took writes during the copy the counts differ:
#      stop the factory's writers (pause the worker and the UI) and run it again.
# --verify-only skips 1-4 and only runs step 5, e.g. after a restore you did by hand.
#
# It does not touch the factory's configuration. When it prints "verified", point DATABASE_URL at the new database:
#   gh secret set DATABASE_URL --repo OWNER/REPO < <(printf %s "$NEW_POOLED_URL")      (GitHub Actions workers)
#   vercel env rm DATABASE_URL production && printf %s "$NEW_POOLED_URL" | vercel env add DATABASE_URL production
#   then redeploy the UI. Keep the old database until the UI and one worker run have worked against the new one.
#
# Needs psql, pg_dump and pg_restore (the `postgresql` client package). Nothing is printed that came from a
# connection string: errors from the tools are scrubbed of the URL and its password.
set -euo pipefail

usage() { sed -n '2,36p' "$0" | sed 's/^# \{0,1\}//'; exit 2; }
die() { printf 'db-cutover: %s\n' "$*" >&2; exit 1; }
say() { printf 'db-cutover: %s\n' "$*"; }

from_ref="" to_ref="" yes=0 keep_usage=0 verify_only=0
while [ $# -gt 0 ]; do
  case "$1" in
  --from) from_ref="${2:-}"; shift 2 ;;
  --to) to_ref="${2:-}"; shift 2 ;;
  --yes) yes=1; shift ;;
  --keep-usage) keep_usage=1; shift ;;
  --verify-only) verify_only=1; shift ;;
  -h | --help) usage ;;
  *) usage ;;
  esac
done
[ -n "$from_ref" ] && [ -n "$to_ref" ] || usage
for tool in psql pg_dump pg_restore; do
  command -v "$tool" >/dev/null 2>&1 || die "$tool is not installed (the postgresql client package)"
done

resolve() {
  local ref="$1" kind rest value
  kind="${ref%%:*}" rest="${ref#*:}"
  case "$kind" in
  env)
    [[ "$rest" =~ ^[A-Za-z_][A-Za-z0-9_]*$ ]] || die "bad variable name in $kind: reference"
    value="${!rest:-}"
    ;;
  file)
    local path="${rest%:*}" key="${rest##*:}"
    [ -r "$path" ] || die "cannot read $path"
    value="$(sed -n "s/^${key}=//p" "$path" | head -n 1)"
    value="${value#\'}" value="${value%\'}" value="${value#\"}" value="${value%\"}"
    ;;
  *) die "a reference is env:NAME or file:PATH:KEY" ;;
  esac
  [ -n "$value" ] || die "the reference points at nothing: $kind:${rest%%:*}..."
  case "$value" in postgres://* | postgresql://*) ;; *) die "the value of a reference is not a postgres:// connection string" ;; esac
  printf '%s' "$value"
}

from_url="$(resolve "$from_ref")"
to_url="$(resolve "$to_ref")"

password_of() {
  local rest="${1#*://}"
  rest="${rest%%@*}"
  [[ "$rest" == *:* ]] && printf '%s' "${rest#*:}"
  return 0
}
secrets=("$from_url" "$to_url")
for u in "$from_url" "$to_url"; do
  p="$(password_of "$u")"
  [ -z "$p" ] || secrets+=("$p")
done

scrub() {
  local line s
  while IFS= read -r line || [ -n "$line" ]; do
    for s in "${secrets[@]}"; do line="${line//"$s"/<secret>}"; done
    printf '%s\n' "$line"
  done
}

# run_url URL COMMAND [ARGS...]: the tool gets the URL as its connection argument; its output is scrubbed.
sql() { # sql URL QUERY  -> rows, one per line, fields separated by |
  PGOPTIONS='-c default_transaction_read_only=off' psql "$1" --no-psqlrc --quiet --tuples-only --no-align --field-separator='|' --set ON_ERROR_STOP=1 --command "$2" 2> >(scrub >&2)
}
sql_ro() {
  PGOPTIONS='-c default_transaction_read_only=on' psql "$1" --no-psqlrc --quiet --tuples-only --no-align --field-separator='|' --set ON_ERROR_STOP=1 --command "$2" 2> >(scrub >&2)
}

identity() { sql_ro "$1" "SELECT current_database() || '@' || coalesce(inet_server_addr()::text, 'socket') || ':' || coalesce(inet_server_port()::text, '')" ; }

tables_query="SELECT quote_ident(schemaname) || '.' || quote_ident(relname) FROM pg_stat_user_tables ORDER BY 1"

count_rows() { # count_rows URL -> "table|rows" per table (db_usage skipped unless it was kept)
  local url="$1" t n
  while IFS= read -r t; do
    [ -n "$t" ] || continue
    case "$t" in public.db_usage) [ "$keep_usage" = 1 ] || continue ;; esac
    n="$(sql_ro "$url" "SELECT count(*) FROM $t")" || return 1
    printf '%s|%s\n' "$t" "$n"
  done < <(sql_ro "$url" "$tables_query")
}

sequences() {
  sql_ro "$1" "SELECT schemaname || '.' || sequencename || '|' || coalesce(last_value::text, 'unused') FROM pg_sequences ORDER BY 1"
}

schema_version() {
  sql_ro "$1" "SELECT coalesce((SELECT max(version)::text FROM schema_migrations), 'none')" 2>/dev/null || echo "no schema_migrations"
}

verify() {
  local bad=0 a b
  say "verifying: row counts, sequences, schema version (source against target)"
  a="$(count_rows "$from_url")" || die "could not count the source's rows"
  b="$(count_rows "$to_url")" || die "could not count the target's rows"
  if [ "$a" != "$b" ]; then
    bad=1
    printf '%-44s %12s %12s\n' "table" "source" "target"
    join -t'|' -a1 -a2 -e MISSING -o 0,1.2,2.2 <(printf '%s\n' "$a" | sort -t'|' -k1,1) <(printf '%s\n' "$b" | sort -t'|' -k1,1) |
      awk -F'|' '$2 != $3 { printf "%-44s %12s %12s   <- differs\n", $1, $2, $3 }'
  fi
  if [ "$(sequences "$from_url")" != "$(sequences "$to_url")" ]; then
    bad=1
    say "sequence positions differ between source and target"
  fi
  if [ "$(schema_version "$from_url")" != "$(schema_version "$to_url")" ]; then
    bad=1
    say "schema version differs: source $(schema_version "$from_url"), target $(schema_version "$to_url")"
  fi
  if [ "$bad" = 1 ]; then
    say "NOT verified. If the source took writes during the copy, stop its writers and run this again."
    return 1
  fi
  local total
  total="$(printf '%s\n' "$a" | awk -F'|' '{ n += $2; t++ } END { printf "%d tables, %d rows", t, n }')"
  say "verified: $total, sequences and schema version equal"
}

if [ "$verify_only" = 1 ]; then
  verify
  exit $?
fi

say "checking both databases"
src_id="$(identity "$from_url")" || die "the source does not answer"
dst_id="$(identity "$to_url")" || die "the target does not answer"
[ "$src_id" != "$dst_id" ] || die "source and target are the same database"
tables_in_target="$(sql_ro "$to_url" "SELECT count(*) FROM pg_stat_user_tables")"
[ "$tables_in_target" = "0" ] || die "the target already has $tables_in_target tables; use a fresh, empty database"
src_size="$(sql_ro "$from_url" "SELECT pg_size_pretty(pg_database_size(current_database()))")"
say "source holds $src_size; the target is empty"

if [ "$yes" != 1 ]; then
  say "this copies the source (read-only) into the target. Stop the factory's writers first, then run again with --yes."
  exit 2
fi

tmp="$(mktemp -d "${TMPDIR:-/tmp}/db-cutover.XXXXXX")"
chmod 700 "$tmp"
trap 'rm -rf "$tmp"' EXIT
dump="$tmp/source.dump"

say "dumping the source"
pg_dump --format=custom --no-owner --no-acl --file="$dump" "$from_url" 2> >(scrub >&2) || die "pg_dump failed"
say "dump is $(du -h "$dump" | cut -f1)"

say "restoring into the target"
pg_restore --no-owner --no-acl --exit-on-error --dbname="$to_url" "$dump" 2> >(scrub >&2) || die "pg_restore failed; the target is partly filled: drop it and make a fresh one"

if [ "$keep_usage" != 1 ] && [ "$(sql_ro "$to_url" "SELECT to_regclass('public.db_usage') IS NOT NULL")" = "t" ]; then
  sql "$to_url" "TRUNCATE db_usage" >/dev/null
  say "db_usage emptied in the target: its month starts at zero"
fi

verify
