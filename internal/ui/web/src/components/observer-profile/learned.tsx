import { useCallback, useEffect, useId, useState } from "react"

import { ApiError, api } from "@/api/client"
import type { LearnedPage } from "@/api/types"
import { RequestLink } from "@/components/command-approvals"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Skeleton } from "@/components/optics/skeleton"
import { toast } from "@/components/optics/sonner"
import { Tile } from "@/components/ui-kit"
import { formatAgoAt } from "@/lib/format"

const LEARNED_MAX = 240

type Row = { id: string; text: string; confirmed: boolean; request?: string; at?: string }

function LearnedRow({ row, busy, onConfirm, onDismiss }: { row: Row; busy: boolean; onConfirm: (text: string) => void; onDismiss: () => void }) {
  const [editing, setEditing] = useState(false)
  const [text, setText] = useState(row.text)
  const field = useId()
  if (editing) {
    return (
      <li className="flex flex-wrap items-center gap-2 py-3">
        <label htmlFor={field} className="sr-only">
          What the Observer remembers
        </label>
        <Input id={field} value={text} maxLength={LEARNED_MAX} autoFocus onChange={(e) => setText(e.target.value)} className="min-w-0 flex-1" />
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
      <div className="min-w-0 flex-1">
        <p className="text-sm text-pretty">{row.text}</p>
        {row.request && (
          <p className="text-muted-foreground mt-0.5 flex min-w-0 gap-1 text-xs">
            <span className="shrink-0">From</span>
            <RequestLink id={row.request} className="text-muted-foreground hover:text-foreground min-w-0 truncate font-normal" />
          </p>
        )}
        {row.at && (
          <p className="text-muted-foreground mt-0.5 text-xs">
            Saved <time dateTime={row.at}>{formatAgoAt(row.at)}</time>
          </p>
        )}
      </div>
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

function Group({ title, rows, busy, act }: { title: string; rows: Row[]; busy: boolean; act: (action: "confirm" | "dismiss", id: string, text?: string) => void }) {
  if (rows.length === 0) return null
  return (
    <div>
      <h3 className="text-muted-foreground text-xs font-medium">{title}</h3>
      <ul className="divide-y">
        {rows.map((r) => (
          <LearnedRow key={`${r.id}-${r.text}`} row={r} busy={busy} onConfirm={(text) => act("confirm", r.id, text)} onDismiss={() => act("dismiss", r.id)} />
        ))}
      </ul>
    </div>
  )
}

export function Learned() {
  const [page, setPage] = useState<LearnedPage | null>(null)
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)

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
      toast.success(action === "confirm" ? "The Observer will use this." : "Forgotten.")
      load()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not save that.")
    } finally {
      setBusy(false)
    }
  }

  const suggestions: Row[] = (page?.suggestions ?? []).map((s) => ({ id: s.id, text: s.text, confirmed: false, request: s.request }))
  const confirmed: Row[] = (page?.confirmed ?? []).map((i) => ({ id: i.id, text: i.text, confirmed: true, at: i.at }))

  return (
    <Tile id="observer-learned" title="Learned" meta={page && page.answers > 0 ? `${page.answers} answers` : undefined} info={page && page.answers > 0 ? "Read from the answers you gave in your 60 most recent conversations." : undefined}>
      {error && (
        <p role="alert" className="text-danger text-sm">
          {error}
        </p>
      )}
      {!page && !error && <Skeleton className="h-16 w-full" />}
      {page && confirmed.length === 0 && suggestions.length === 0 && (
        <p className="text-muted-foreground text-sm">{page.answers === 0 ? "Nothing yet. It learns from the questions you answer in conversations." : "Nothing new to confirm."}</p>
      )}
      <Group title="Confirm to use" rows={suggestions} busy={busy} act={(a, id, text) => void act(a, id, text)} />
      {suggestions.length > 0 && <p className="text-muted-foreground text-xs">The Observer ignores a suggestion until you confirm it.</p>}
      <Group title="In use" rows={confirmed} busy={busy} act={(a, id, text) => void act(a, id, text)} />
    </Tile>
  )
}
