import { STEPS, type PipState } from "../lib/factory-script"

const stateWord: Record<PipState, string> = { idle: "waiting", run: "running", pass: "passed", fail: "failed" }

export function LanePips({ pips }: { pips: PipState[] }) {
  return (
    <ol role="list" className="flex gap-[3px]">
      {STEPS.map((s, i) => (
        <li key={s.name} className="pip" data-s={pips[i]}>
          <span aria-hidden="true" className="sm:hidden">{i + 1}</span>
          <span aria-hidden="true" className="hidden sm:inline">{s.short}</span>
          <span className="sr-only">{`${s.name}: ${stateWord[pips[i]]}`}</span>
        </li>
      ))}
    </ol>
  )
}
