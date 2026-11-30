import { X } from "@phosphor-icons/react"
import { useState, type KeyboardEvent } from "react"

import { Badge } from "@/components/optics/badge"
import { Input } from "@/components/optics/input"

export function LabelEditor({ value, onChange, suggestions, id, disabled }: { value: string[]; onChange: (labels: string[]) => void; suggestions: string[]; id: string; disabled?: boolean }) {
  const [draft, setDraft] = useState("")
  const add = (raw: string) => {
    const next = raw.split(",").map((l) => l.trim()).filter((l) => l !== "" && !value.includes(l))
    if (next.length > 0) onChange([...value, ...next])
    setDraft("")
  }
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter" || e.key === ",") {
      // The Enter that confirms an IME candidate reports keyCode 229 on Safari, where isComposing is already false.
      e.preventDefault()
      if (e.nativeEvent.isComposing || e.keyCode === 229) return
      add(draft)
    } else if (e.key === "Backspace" && draft === "" && value.length > 0 && !e.nativeEvent.isComposing) {
      onChange(value.slice(0, -1))
    }
  }
  const offered = suggestions.filter((s) => !value.includes(s)).slice(0, 8)
  return (
    <div className="space-y-2">
      {value.length > 0 && (
        <ul className="flex flex-wrap gap-1" aria-label="Labels">
          {value.map((l) => (
            <li key={l}>
              <Badge variant="secondary" className="gap-1 pr-1">
                {l}
                <button type="button" aria-label={`Remove label ${l}`} disabled={disabled} onClick={() => onChange(value.filter((x) => x !== l))} className="hover:text-foreground rounded outline-none focus-visible:ring-2">
                  <X className="size-3" aria-hidden />
                </button>
              </Badge>
            </li>
          ))}
        </ul>
      )}
      <Input id={id} value={draft} disabled={disabled} onChange={(e) => setDraft(e.target.value)} onKeyDown={onKey} onBlur={() => add(draft)} placeholder="Type a label and press Enter" autoComplete="off" />
      {offered.length > 0 && (
        <div className="flex flex-wrap items-center gap-1 text-xs">
          <span className="text-muted-foreground">Used here:</span>
          {offered.map((s) => (
            <button key={s} type="button" disabled={disabled} onClick={() => add(s)} className="text-muted-foreground hover:text-foreground rounded border px-1.5 py-0.5 outline-none focus-visible:ring-2">
              {s}
            </button>
          ))}
        </div>
      )}
    </div>
  )
}
