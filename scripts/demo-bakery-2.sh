#!/usr/bin/env bash
# The bakery proof's second request on the blog demo-bakery.sh built: reader comments plus a bug report.
#   scripts/demo-bakery-2.sh WORKDIR "BUG REPORT" [OWNER/REPO]
# WORKDIR is the first run's (its state home and bakery-blog repo). The bug report is the person's own words
# about something the first blog does wrong; the Analyzer's repro must fail on it.
set -euo pipefail
WORK="${1:?usage: demo-bakery-2.sh WORKDIR \"BUG REPORT\" [OWNER/REPO]}"
BUG="${2:?describe a bug in the first blog}"
GH="${3:-}"
T="${T12_BIN:-$(cd "$(dirname "$0")/.." && pwd)/bin}/t12" # T12_BIN: another build's folder
[ -x "$T" ] || { echo "build first: go build -o bin/ ./cmd/... (from the repository root)" >&2; exit 1; }
H="$WORK/home"
P="$WORK/bakery-blog"
[ -d "$P/.git" ] || { echo "no project at $P: run demo-bakery.sh $WORK first" >&2; exit 1; }

"$T" ask --home "$H" --project-dir "$P" "Customers should be able to leave a short comment under a post, \
and I approve each comment before anyone else sees it. Reader comments are now wanted; online ordering and customer \
accounts stay out. Also a bug: $BUG" | tee "$WORK/ask-2.txt"
R="$(sed -n 's/^conversation: \([^ ]*\).*/\1/p' "$WORK/ask-2.txt")"
[ -n "$R" ] || { echo "t12 ask printed no conversation id" >&2; exit 1; }
if ! grep -q '^ready:' "$WORK/ask-2.txt"; then
  "$T" ask --home "$H" --conversation "$R" --answer "Customers read and comment; I, Lan, write posts and approve comments. \
A customer opens a post, writes a comment and sends it; I approve it and it shows under the post. I review it before it goes live." \
    | tee "$WORK/ask-2b.txt"
fi
"$T" confirm --home "$H" --conversation "$R" --acceptor Lan --project-dir "$P" --name bakery-blog ${GH:+--github "$GH"}
# merge_policy parks a lane for a person's OK: the Operator ($USER) and the acceptor (Lan) give theirs, and
# the run goes on, at most five times.
approved=0
for _ in 1 2 3 4 5; do
  if "$T" run --home "$H" --conversation "$R" | tee "$WORK/run-2.txt"; then approved=1; break; fi
  grep -q "waiting for approval" "$WORK/run-2.txt" || exit 1
  for lane in $(sed -n 's/^- lane \([^:]*\):.*/\1/p' "$WORK/run-2.txt"); do
    "$T" approve --home "$H" --conversation "$R" --lane "$lane" --by "$USER" || true
    "$T" approve --home "$H" --conversation "$R" --lane "$lane" --by Lan || true
  done
done
# The fifth round's approvals still need a run to take effect.
[ "$approved" = 1 ] || "$T" run --home "$H" --conversation "$R" | tee "$WORK/run-2.txt"
"$T" conversation verify --home "$H" --conversation "$R"
echo "conversation: $R  scratch home: $H  project: $P"
