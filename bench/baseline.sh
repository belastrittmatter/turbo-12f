#!/usr/bin/env bash
# Every task on every harness, REPEATS times (default 3), one after another, then pass@k/pass^k/spread and FactoryBench comparison.
#   [TASKS="tasks/a.json tasks/b.json"] [HARNESSES="omp claude"] [REPEATS=3] ./baseline.sh
# Each harness+repeat is its own ARM (t12-<harness>-r<k>): FactoryBench merges the runs of one factory on one
# issue into one unit, so a repeat under the same arm would not count as a second run.
# Writes $T12_BENCH_HOME/baselines/<stamp>.txt: one `bench:` line per run (`not-run` when bench.sh stopped before the flow),
# then `t12-bench summarize` and `factorybench report factories --by config`.
set -uo pipefail
B="$(cd "$(dirname "$0")" && pwd)"
D="${T12_BENCH_HOME:-$HOME/projects/t12-bench}"
trap 'echo "baseline: interrupted"; exit 130' INT TERM
mkdir -p "$D/baselines"
sum="$D/baselines/$(date +%Y%m%d-%H%M%S)-$$.txt"

if [ -n "${T12_BENCH_HELPER:-}" ]; then
  t12_bench="$T12_BENCH_HELPER"
elif [ -f "$B/../go.mod" ]; then
  mkdir -p "$D/bin"
  go -C "$B/.." build -o "$D/bin/t12-bench" ./cmd/t12-bench
  t12_bench="$D/bin/t12-bench"
else
  echo "baseline: cannot resolve t12-bench (set T12_BENCH_HELPER or run from factory/bench)" >&2
  exit 1
fi

for r in $(seq 1 "${REPEATS:-3}"); do
  for h in ${HARNESSES:-omp}; do
    for t in ${TASKS:-"$B"/tasks/*.json}; do
      "$B/bench.sh" "$t" "$h" "t12-$h-r$r" 2>&1 | tee "$sum.run" | sed 's/^/  /'
      grep -E '^bench: (pass|fail) ' "$sum.run" | tail -1 >>"$sum" ||
        echo "bench: not-run arm=t12-$h-r$r task=$(basename "$t" .json) (bench.sh stopped before the flow)" >>"$sum"
    done
  done
done
rm -f "$sum.run"

summary_out="$("$t12_bench" summarize --log "$sum" 2>&1)" || summary_out="bench summary unavailable: $summary_out"
{
  echo
  printf '%s\n' "$summary_out"
  echo
  "$D/fb/factorybench" report factories --by config --db "$D/fb/fb.db"
} >>"$sum"
cat "$sum"
echo "summary: $sum"
