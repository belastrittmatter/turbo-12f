import { CheckCircle, XCircle } from "@phosphor-icons/react"

import type { GateInfo } from "@/api/types"

/** What the release gate looked at: the checks it ran, the tree it ran them on, and who else is in this release. */
export function GateBody({ g }: { g: GateInfo }) {
  return (
    <div className="grid gap-4 @4xl/main:grid-cols-2">
      {g.checks.length > 0 && (
        <table className="w-full rounded-lg border text-sm">
          <caption className="sr-only">Release checks</caption>
          <tbody>
            {g.checks.map((c) => (
              <tr key={c.name} className="border-b last:border-0">
                <th scope="row" className="px-3 py-2 text-left font-normal">
                  {c.name}
                </th>
                <td className="px-3 py-2 text-right">
                  <span className="inline-flex items-center gap-1.5">
                    {c.verdict.toLowerCase() === "pass" ? <CheckCircle className="text-success size-4" weight="fill" aria-hidden /> : <XCircle className="text-danger size-4" weight="fill" aria-hidden />}
                    {c.verdict}
                  </span>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <div className="space-y-3 text-sm">
        {g.requests.length > 0 && (
          <ul className="rounded-lg border px-3" aria-label="Conversations in this release">
            {g.requests.map((r) => (
              <li key={r.request} className="flex flex-wrap justify-between gap-2 border-b py-2 last:border-0">
                <span className="font-mono text-xs">{r.request}</span>
                <span className="text-muted-foreground">{r.standing}</span>
              </li>
            ))}
          </ul>
        )}
        <p className="text-muted-foreground text-xs">
          Staging tree <code className="font-mono">{g.tree}</code>
        </p>
        {g.production && <p className="text-muted-foreground text-xs">Production: {g.production}.</p>}
      </div>
    </div>
  )
}
