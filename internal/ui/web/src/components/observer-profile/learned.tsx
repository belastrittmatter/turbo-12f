import { useCallback, useEffect, useId, useState } from "react"

import { ApiError, api } from "@/api/client"
import type { LearnedItem, LearnedPage } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { toast } from "@/components/optics/sonner"
import { Skeleton } from "@/components/optics/skeleton"

/** The longest thing the Observer remembers, as the factory allows. */
const LEARNED_MAX = 240

type Row = { id: string; text: string; confirmed: boolean }

function LearnedRow({ row, max, busy, onConfirm, onDismiss }: { row: Row; max: number; busy: boolean; onConfirm: (text: string) => void; onDismiss: () => void }) {
  const [editing, setEditing] = useState(false)
  const [text, setText] = useState(row.text)
  const field = useId()
  if (editing) {
    return (
      <li className="flex flex-wrap items-center gap-2 py-3">
        <label htmlFor={field} className="sr-only">
          What the Observer remembers
        </label>
        <Input id={field} value={text} maxLength={max} autoFocus onChange={(e) => setText(e.target.value)} className="min-w-0 flex-1" />
        <Button
          type="button"
          size="sm"
          disabled={busy || text.trim() === ""}
          onClick={() => {
            onConfirm(text.trim())
            setEditing(false)
          }}
        >
          Save
        </Button>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          onClick={() => {
            setText(row.text)
            setEditing(false)
          }}
        >
          Cancel
        </Button>
      </li>
    )
  }
  return (
    <li className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 py-3">
      <p className="min-w-0 flex-1 text-sm text-pretty">{row.text}</p>
      <div className="flex shrink-0 items-center gap-1.5">
        {!row.confirmed && (
          <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() => onConfirm(row.text)}>
            Confirm
          </Button>
        )}
        <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={() => setEditing(true)}>
          Edit
        </Button>
        <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={onDismiss}>
          {row.confirmed ? "Forget" : "Not me"}
        </Button>
      </div>
    </li>
  )
}

/**
 * What the Observer picked up from the person's own answers. A suggestion does nothing until it is confirmed (as
 * written or edited); what is confirmed can be edited or forgotten at any time.
 */
export function LearnedFromAnswers() {
  const [page, setPage] = useState<LearnedPage | null>(null)
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  const heading = useId()

  const load = useCallback((signal?: AbortSignal) => {
    api.get<LearnedPage>("/api/account/learned", signal).then(
      (p) => {
        setPage(p)
        setError("")
      },
      (err: unknown) => {
        if (signal?.aborted) return
        setError(err instanceof ApiError ? err.message : "Could not read your answers.")
      },
    )
  }, [])

  useEffect(() => {
    const ctl = new AbortController()
    load(ctl.signal)
    return () => ctl.abort()
  }, [load])

  const act = async (action: "confirm" | "dismiss", id: string, text = "") => {
    setBusy(true)
    try {
      await api.post("/api/account/learned", { action, id, text })
      toast.success(action === "confirm" ? "The Observer will use this." : "Removed.")
      load()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not save that.")
    } finally {
      setBusy(false)
    }
  }

  const confirmed: Row[] = (page?.confirmed ?? []).map((i: LearnedItem) => ({ id: i.id, text: i.text, confirmed: true }))
  const suggestions: Row[] = (page?.suggestions ?? []).map((s) => ({ id: s.id, text: s.text, confirmed: false }))

  return (
    <section aria-labelledby={heading} className="space-y-4">
      <div>
        <h2 id={heading} className="text-lg font-semibold">
          Learned from your answers
        </h2>
        <p className="text-muted-foreground mt-1 text-sm text-pretty">
          The Observer reads the questions you answered in your conversations. It only uses what you confirm here, and you can change or forget any of it.
        </p>
      </div>
      {error && (
        <p role="alert" className="text-danger text-sm">
          {error}
        </p>
      )}
      {!page && !error && <Skeleton className="h-16 w-full" />}
      {page && confirmed.length === 0 && suggestions.length === 0 && (
        <p className="text-muted-foreground text-sm text-pretty">
          {page.answers === 0
            ? "Nothing yet. Answer a few questions in your conversations and what the Observer notices will show up here for you to confirm."
            : "Nothing new to confirm."}
        </p>
      )}
      {suggestions.length > 0 && (
        <div>
          <h3 className="text-sm font-medium">Waiting for you to confirm</h3>
          <ul className="divide-y">
            {suggestions.map((r) => (
              <LearnedRow key={r.id} row={r} max={LEARNED_MAX} busy={busy} onConfirm={(text) => void act("confirm", r.id, text)} onDismiss={() => void act("dismiss", r.id)} />
            ))}
          </ul>
        </div>
      )}
      {confirmed.length > 0 && (
        <div>
          <h3 className="text-sm font-medium">The Observer remembers</h3>
          <ul className="divide-y">
            {confirmed.map((r) => (
              <LearnedRow
                key={`${r.id}-${r.text}`}
                row={r}
                max={LEARNED_MAX}
                busy={busy}
                onConfirm={(text) => void act("confirm", r.id, text)}
                onDismiss={() => void act("dismiss", r.id)}
              />
            ))}
          </ul>
        </div>
      )}
    </section>
  )
}
