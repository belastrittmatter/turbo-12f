import { STEPS, type PipState } from "../lib/factory-script"

const stateWord: Record<PipState, string> = { idle: "waiting", run: "running", pass: "passed", fail: "failed" }

export function LanePips({ pips }: { pips: PipState[] }) {
  return (
    <ol className="flex gap-[3px]" aria-label="Lane steps">
      {STEPS.map((s, i) => (
        <li key={s.name} className="pip" data-s={pips[i]} title={`${s.name}: ${stateWord[pips[i]]}`}>
          <span className="sm:hidden">{i + 1}</span>
          <span className="hidden sm:inline">{s.short}</span>
        </li>
      ))}
    </ol>
  )
}
