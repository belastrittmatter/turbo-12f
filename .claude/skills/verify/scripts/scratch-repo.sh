#!/usr/bin/env bash
# Make a disposable project repo + state home + task file for the factory, and run `t12 init`.
#
#   scripts/scratch-repo.sh <name> [--profile-extra '"key": value,']     # e.g. scratch-repo.sh lane
#
# Prints `export` lines (eval them) and saves them to $T12V_ROOT/work/<name>/env.sh:
# T12V_REPO, T12V_HOME, T12V_TASK, T12V_TASK_ID. A name can be used once per root.
# The project is the same shell toy the repo's own e2e tests use (tests/e2e/core/helpers_test.go):
#   app.sh        greet() { echo v1; }            <- the "bug": the criterion wants v2
#   .claude/skills/verify/SKILL.md   the verify skill prepare demands
#   tests/unit/   the unit tier is `for f in tests/unit/*.sh; do sh $f; done`, so a tier costs ms
# Profile .t12/project.json (version 3) is committed on `main`, which is where `prepare` reads it.
# Task refactor_skip_max_lines=0 forces the refactor step so the whole lane is exercised.
source "$(dirname "${BASH_SOURCE[0]}")/common.sh"
t12v_require_root
name="${1:?usage: scratch-repo.sh <name> [--profile-extra '\"key\": value,']}"; shift
extra=""
if [ "${1:-}" = "--profile-extra" ]; then extra="${2:?}"; shift 2; fi

dir="$T12V_ROOT/work/$name"
[ ! -e "$dir" ] || t12v_die "$dir already exists; pick another name"
repo="$dir/repo"; home="$dir/state"; task="$dir/task.json"
mkdir -p "$dir"
g() { "$T12V_SKILL_DIR/scripts/t12v.sh" git -C "$repo" "$@"; }

"$T12V_SKILL_DIR/scripts/t12v.sh" git init -q -b main "$repo"
g config user.name t12-verify; g config user.email t12-verify@example.invalid; g config commit.gpgsign false
printf 'greet() { echo v1; }\n' > "$repo/app.sh"
# prepare refuses a project with no committed verify skill (D13): the toy commits the smallest one.
mkdir -p "$repo/.claude/skills/verify"
printf -- '---\nname: verify\ndescription: Drive the toy greet() the way a user does: source app.sh and read what greet prints.\n---\n\n# Verify the toy\n\nLaunch: nothing to start. Drive: `. ./app.sh; greet`. Evidence: the printed line.\n' > "$repo/.claude/skills/verify/SKILL.md"
mkdir -p "$repo/.t12"
cat > "$repo/.t12/project.json" <<EOF
{
  $extra
  "version": 3,
  "name": "t12-verify-toy",
  "assertion_pattern": "FAIL",
  "tiers": {
    "unit": {
      "command": ["sh", "-c", "for f in tests/unit/*.sh; do [ -e \"\$f\" ] || continue; sh \"\$f\" || exit 1; done"],
      "globs": ["tests/unit/**"]
    }
  }
}
EOF

g add -A; g commit -qm base
cat > "$task" <<'EOF'
{
  "id": "toy-1",
  "title": "greet says v2",
  "base": "main",
  "acceptance_criteria": ["greet prints v2", "greet no longer prints v1"],
  "static": [{"name": "unit", "command": ["true"]}],
  "time_limit_s": 600, "op_limit": 50, "repair_cap": 2, "refactor_skip_max_lines": 0
}
EOF
"$T12V_SKILL_DIR/scripts/t12v.sh" t12 init --repo "$repo" --home "$home" >&2
printf "export T12V_REPO='%s' T12V_HOME='%s' T12V_TASK='%s' T12V_TASK_ID='toy-1'\n" "$repo" "$home" "$task" | tee "$dir/env.sh"
