import { FloppyDisk } from "@phosphor-icons/react"
import { useState, type ReactNode } from "react"

import type { PrefField } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { sentence, unquote } from "@/components/project-settings/pref-labels"
import { formatReasoning } from "@/lib/reasoning"
import type { RunAction } from "@/lib/use-actions"

function choiceLabel(key: string, v: string): string {
  if (!key.endsWith(".thinking")) return v
  return v === "default" ? "Harness default" : formatReasoning(v)
}

/** What a tooltip on a field says: the help, the allowed range, and in the Detailed view the key and file. */
export function fieldTip(f: PrefField, detailed: boolean, extra?: string): ReactNode {
  const range = f.kind === "number" && f.max > 0 ? `Between ${f.min} and ${f.max}.` : ""
  const lines = [sentence(f.help), range, extra ?? ""].filter(Boolean).join(" ")
  return (
    <>
      {lines}
      {detailed && <span className="mt-1 block font-mono text-xs">{f.key + " · " + f.file}</span>}
    </>
  )
}

/** The form that proposes a new value for one preference; shared by the field rows and the role-model table. */
export function FieldForm({ f, project, pending, run, onDone }: { f: PrefField; project: string; pending: boolean; run: RunAction; onDone: () => void }) {
  const raw = unquote(f.value)
  const choices = (f.enum ?? []).map((v) => ({ value: v, label: choiceLabel(f.key, v) }))
  const [value, setValue] = useState(f.kind === "choice" && raw === "" ? (choices[0]?.value ?? "") : raw)
  const [why, setWhy] = useState("")
  const id = `pref-${f.key}`
  return (
    <form
      className="grid gap-3 pt-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] sm:items-end"
      onSubmit={(e) => {
        e.preventDefault()
        void run(`/api/p/${encodeURIComponent(project)}/preferences`, { key: f.key, value, why: why.trim() }, f.safety ? "Saved. It waits for an Operator to approve it." : "Saved.").then(
          (ok) => ok && onDone(),
        )
      }}
    >
      <div className="grid gap-1.5">
        <Label htmlFor={id} id={`${id}-label`}>
          New value
        </Label>
        {f.kind === "choice" ? (
          <Select value={value} onValueChange={(v) => setValue(String(v))} items={choices}>
            <SelectTrigger id={id} aria-labelledby={`${id}-label`} className="h-9 w-full text-sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {choices.map((c) => (
                <SelectItem key={c.value} value={c.value}>
                  {c.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : f.kind === "number" ? (
          <Input id={id} type="number" min={f.min} max={f.max} value={value} onChange={(e) => setValue(e.target.value)} required className="h-9 font-mono text-sm" />
        ) : (
          <Input id={id} value={value} onChange={(e) => setValue(e.target.value)} placeholder={f.kind} required className="h-9 font-mono text-sm" />
        )}
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor={`${id}-why`}>Why</Label>
        <Input id={`${id}-why`} value={why} onChange={(e) => setWhy(e.target.value)} required autoComplete="off" className="h-9 text-sm" />
      </div>
      <div className="flex gap-2">
        <Button type="submit" className="h-9" disabled={pending}>
          <FloppyDisk aria-hidden /> Save
        </Button>
        <Button type="button" variant="ghost" className="h-9" onClick={onDone}>
          Cancel
        </Button>
      </div>
    </form>
  )
}
