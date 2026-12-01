import type { PrefField, PrefsPage } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Tip } from "@/components/optics/tooltip"
import { FieldForm, fieldTip } from "@/components/project-settings/field-form"
import { prefLabel, prefValueText, roleKey } from "@/components/project-settings/pref-labels"
import { ownerOf } from "@/lib/owners"
import type { RunAction } from "@/lib/use-actions"
import { cn } from "@/lib/utils"

type Part = "harness" | "model" | "thinking"

const columns: { part: Part; label: string; mono?: boolean; width?: string }[] = [
  { part: "harness", label: "Agent", width: "w-32" },
  { part: "model", label: "Model", mono: true },
  { part: "thinking", label: "Reasoning", width: "w-36" },
]

/** The roles a person can tune, in the order the factory reads them. The owner only colours the dot. */
const roleRows: { role: string; label: string; owner: string }[] = [
  { role: "default", label: "Every step", owner: "factory" },
  { role: "review", label: "Review", owner: "code-review" },
  { role: "judge", label: "Spec judge", owner: "factory" },
  { role: "explorer", label: "QC explorer", owner: "qa" },
  { role: "observer", label: "Observer", owner: "factory" },
]

/** The agent, model and reasoning of every role as one table. An Operator opens the same form as any other field. */
export function RoleModels({
  fields,
  d,
  operator,
  editing,
  setEditing,
  pending,
  run,
}: {
  fields: PrefField[]
  d: PrefsPage
  operator: boolean
  editing: string | null
  setEditing: (key: string | null) => void
  pending: boolean
  run: RunAction
}) {
  const cell = new Map<string, PrefField>()
  const extraRoles: string[] = []
  for (const f of fields) {
    const k = roleKey(f.key)
    if (!k) continue
    cell.set(`${k.role}.${k.part}`, f)
    if (!roleRows.some((r) => r.role === k.role) && !extraRoles.includes(k.role)) extraRoles.push(k.role)
  }
  const rows = [...roleRows, ...extraRoles.map((role) => ({ role, label: role.charAt(0).toUpperCase() + role.slice(1), owner: "factory" }))].filter((r) =>
    columns.some((c) => cell.has(`${r.role}.${c.part}`)),
  )
  if (rows.length === 0) return null
  const open = editing ? [...cell.values()].find((f) => f.key === editing) : undefined

  return (
    <div>
      <table className="w-full text-sm">
        <thead>
          <tr className="text-muted-foreground text-left text-xs">
            <th scope="col" className="w-40 py-2 font-normal">
              Step
            </th>
            {columns.map((c) => (
              <th key={c.part} scope="col" className={cn("py-2 font-normal", c.width)}>
                {c.label}
              </th>
            ))}
          </tr>
        </thead>
        <tbody className="divide-y border-y">
          {rows.map((r) => {
            const owner = ownerOf(r.owner)
            const unset = r.role === "default" ? "Default" : "–"
            return (
              <tr key={r.role}>
                <th scope="row" className="py-1.5 pr-3 text-left font-medium">
                  <span className="flex items-center gap-2">
                    <span className={cn("size-2 shrink-0 rounded-full", owner.bg)} aria-hidden />
                    {r.label}
                  </span>
                </th>
                {columns.map((c) => {
                  const f = cell.get(`${r.role}.${c.part}`)
                  if (!f) {
                    return (
                      <td key={c.part} className="text-muted-foreground py-1.5">
                        –
                      </td>
                    )
                  }
                  const text = prefValueText(f)
                  const value = (
                    <span className={cn("truncate", !text && "text-muted-foreground", text && c.mono && "font-mono text-[0.8125rem]")}>{text || unset}</span>
                  )
                  const tip = fieldTip(f, d.detailed, f.safety ? "An Operator approves a change first." : "")
                  return (
                    <td key={c.part} className="max-w-0 py-1.5">
                      {operator ? (
                        <Tip label={tip}>
                          <Button type="button" variant="ghost" size="sm" className="-ml-2.5 max-w-full justify-start font-normal" disabled={pending} aria-label={`Change ${prefLabel(f.key)}`} onClick={() => setEditing(f.key)}>
                            {value}
                          </Button>
                        </Tip>
                      ) : (
                        <Tip label={tip}>
                          <span tabIndex={0} className="flex outline-none">
                            {value}
                          </span>
                        </Tip>
                      )}
                    </td>
                  )
                })}
              </tr>
            )
          })}
        </tbody>
      </table>
      {operator && open && (
        <div className="mt-3 rounded-lg border p-4">
          <p className="text-sm font-medium">{prefLabel(open.key)}</p>
          <FieldForm key={`${open.key}:${open.value}`} f={open} project={d.project} pending={pending} run={run} onDone={() => setEditing(null)} />
        </div>
      )}
    </div>
  )
}
