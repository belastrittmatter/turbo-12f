#!/usr/bin/env bash
# The skeleton proof (Build plan S14): one bakery request from a sentence to a release pull request.
#   scripts/demo-bakery.sh WORKDIR [OWNER/REPO]
# WORKDIR gets a fresh scratch home and project repo (never /tmp on Linux: it is a small tmpfs there). The
# conversation itself lives in the database, so DATABASE_URL must be set (shell or ~/.config/t12/env).
# OWNER/REPO is the GitHub repository for the release pull request; without it the PR body is stored only.
set -euo pipefail
WORK="${1:?usage: demo-bakery.sh WORKDIR [OWNER/REPO]}"
GH="${2:-}"
T="${T12_BIN:-$(cd "$(dirname "$0")/.." && pwd)/bin}/t12" # T12_BIN: another build's folder
[ -x "$T" ] || { echo "build first: go build -o bin/ ./cmd/... (from the repository root)" >&2; exit 1; }
H="$WORK/home"
P="$WORK/bakery-blog"
rm -rf "$H" "$P"
mkdir -p "$WORK"

# No repository yet: a draft conversation; confirm creates the project repo at $P.
"$T" ask --home "$H" --draft "I want a blog for my bakery" | tee "$WORK/ask-1.txt"
R="$(sed -n 's/^conversation: \([^ ]*\).*/\1/p' "$WORK/ask-1.txt")"
[ -n "$R" ] || { echo "t12 ask printed no conversation id" >&2; exit 1; }
"$T" ask --home "$H" --conversation "$R" --answer "Local customers read the blog; I (Lan, the owner) write and manage posts. \
Main journey: I sign in, write a post about today's fresh bake with a tag, publish it, and a customer opens the home page \
and reads it. Leave out online ordering, reader comments and customer accounts. I, Lan, review it and decide when it goes live."
# The spec gate's fresh check may still find points it cannot settle; Lan leaves them to the factory, as a person
# in a hurry would, and confirms again (at most three times).
for attempt in 1 2 3 4; do
  if "$T" confirm --home "$H" --conversation "$R" --acceptor Lan --project-dir "$P" --name bakery-blog ${GH:+--github "$GH"} \
    2>&1 | tee "$WORK/confirm.txt"; then
    break
  fi
  grep -q "start gate is open" "$WORK/confirm.txt" && [ "$attempt" -lt 4 ] || exit 1
  "$T" ask --home "$H" --conversation "$R" --answer "You decide." | tee "$WORK/ask-decide-$attempt.txt"
done
# merge_policy parks a lane for a person's OK: the Operator ($USER) and the acceptor (Lan) give theirs, and
# the run goes on, at most five times.
approved=0
for _ in 1 2 3 4 5; do
  if "$T" run --home "$H" --conversation "$R" | tee "$WORK/run.txt"; then approved=1; break; fi
  grep -q "waiting for approval" "$WORK/run.txt" || exit 1
  for lane in $(sed -n 's/^- lane \([^:]*\):.*/\1/p' "$WORK/run.txt"); do
    "$T" approve --home "$H" --conversation "$R" --lane "$lane" --by "$USER" || true
    "$T" approve --home "$H" --conversation "$R" --lane "$lane" --by Lan || true
  done
done
# The fifth round's approvals still need a run to take effect.
[ "$approved" = 1 ] || "$T" run --home "$H" --conversation "$R" | tee "$WORK/run.txt"
"$T" conversation verify --home "$H" --conversation "$R"
echo "conversation: $R  scratch home: $H  project: $P"
