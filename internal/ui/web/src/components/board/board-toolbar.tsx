import { ArrowsClockwise, Funnel } from "@phosphor-icons/react"

import type { BoardAssignee } from "@/api/types"
import { AssigneeSelect } from "@/components/board/assignee-select"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Label } from "@/components/optics/label"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/optics/popover"
import { Chips, SearchInput } from "@/components/ui-kit"
import { toneClasses, type Tone } from "@/components/status"
import { activeFilterCount, confidenceLabels, githubUnreadable, noFilters, type BoardFilters, type BoardScope } from "@/lib/board"
import { formatAgo } from "@/lib/format"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

const factoryScopes: { value: BoardScope; label: string }[] = [
  { value: "all", label: "All" },
  { value: "mine", label: "Mine" },
  { value: "needs", label: "Needs you" },
  { value: "unassigned", label: "Unassigned" },
]

const clientScopes: { value: BoardScope; label: string }[] = [
  { value: "all", label: "All" },
  { value: "mine", label: "My tickets" },
  { value: "needs", label: "Needs you" },
]

export function FilterMenu({ filters, onChange, labels, assignees }: { filters: BoardFilters; onChange: (f: BoardFilters) => void; labels: string[]; assignees: BoardAssignee[] }) {
  const count = activeFilterCount(filters)
  const toggle = (l: string) => onChange({ ...filters, labels: filters.labels.includes(l) ? filters.labels.filter((x) => x !== l) : [...filters.labels, l] })
  return (
    <Popover>
      <PopoverTrigger
        render={
          <Button type="button" variant="outline" aria-label={count > 0 ? `Filter, ${count} active` : "Filter"}>
            <Funnel aria-hidden /> Filter
            {count > 0 && (
              <Badge variant="secondary" className="h-4 min-w-4 px-1 text-[0.65rem] tabular-nums">
                {count}
              </Badge>
            )}
          </Button>
        }
      />
      <PopoverContent align="start" className="w-80 max-w-[calc(100vw-2rem)] gap-4">
        <div className="grid gap-1.5">
          <Label>Labels</Label>
          {labels.length === 0 ? (
            <p className="text-muted-foreground text-xs">No issue has a label yet.</p>
          ) : (
            <div className="flex flex-wrap gap-1.5">
              {labels.map((l) => (
                <button
                  key={l}
                  type="button"
                  aria-pressed={filters.labels.includes(l)}
                  onClick={() => toggle(l)}
                  className={cn(
                    "focus-visible:ring-ring/50 rounded-full border px-2.5 py-0.5 text-xs outline-none focus-visible:ring-2",
                    filters.labels.includes(l) ? "bg-foreground text-background border-foreground" : "text-muted-foreground hover:text-foreground",
                  )}
                >
                  {l}
                </button>
              ))}
            </div>
          )}
        </div>
        <div className="grid gap-1.5">
          <Label>Assignee</Label>
          <AssigneeSelect value={filters.assignee} assignees={assignees} onChange={(id) => onChange({ ...filters, assignee: id })} label="Filter by assignee" className="w-full" />
        </div>
        <div className="grid gap-1.5">
          <Label>Confidence at least</Label>
          <div role="group" aria-label="Minimum confidence" className="flex gap-1">
            {[0, 1, 2, 3, 4, 5].map((n) => (
              <Tip key={n} label={confidenceLabels[n]}>
                <button
                  type="button"
                  aria-pressed={filters.minConfidence === n}
                  onClick={() => onChange({ ...filters, minConfidence: n })}
                  className={cn(
                    "focus-visible:ring-ring/50 h-7 flex-1 rounded-md border text-xs tabular-nums outline-none focus-visible:ring-2",
                    filters.minConfidence === n ? "bg-foreground text-background border-foreground" : "text-muted-foreground hover:text-foreground",
                  )}
                >
                  {n}
                </button>
              </Tip>
            ))}
          </div>
        </div>
        <Button type="button" variant="ghost" size="sm" disabled={count === 0} onClick={() => onChange({ ...noFilters, scope: filters.scope, query: filters.query })} className="justify-self-start">
          Clear filters
        </Button>
      </PopoverContent>
    </Popover>
  )
}

export function BoardToolbar({
  view,
  live,
  filters,
  onChange,
  labels,
  assignees,
  counts,
  lastSyncedAt,
  syncError,
  retryAfter,
  warnings,
  failure,
  syncing,
  showSync,
  onSync,
}: {
  view: "client" | "factory"
  /** A card is being worked on, so the board reads itself again every few seconds. */
  live: boolean
  filters: BoardFilters
  onChange: (f: BoardFilters) => void
  labels: string[]
  assignees: BoardAssignee[]
  counts: Record<BoardScope, number>
  lastSyncedAt?: number
  syncError?: string
  retryAfter?: number
  /** What the last sync in this browser returned as warnings. */
  warnings: string[]
  /** Why the last sync in this browser failed, when it did. */
  failure: string
  syncing: boolean
  showSync: boolean
  onSync: () => void
}) {
  const status = syncStatus({ syncing, warnings, failure, retryAfter, syncError, lastSyncedAt })
  const client = view === "client"
  const scopes = client ? clientScopes : factoryScopes
  return (
    <div className="mb-4 flex flex-wrap items-center gap-2">
      <Chips label="Which cards" value={filters.scope} onChange={(scope) => onChange({ ...filters, scope })} options={scopes.map((s) => ({ ...s, count: counts[s.value] }))} />
      {!client && <FilterMenu filters={filters} onChange={onChange} labels={labels} assignees={assignees} />}
      <SearchInput value={filters.query} onChange={(query) => onChange({ ...filters, query })} label="Search cards" placeholder="Search cards" className="w-full sm:w-56" />
      <div className="text-muted-foreground ml-auto flex items-center gap-3 text-xs">
        {live && (
          <span role="status" className="flex items-center gap-1.5">
            <span aria-hidden className="bg-info size-1.5 animate-pulse rounded-full motion-reduce:animate-none" />
            Updating live
          </span>
        )}
        {showSync && !client && (
          <div className="flex items-center gap-1.5" role="status">
            <Tip label={status.tip}>
              <span className={cn("flex items-center gap-1.5", status.tone === "warn" && "text-foreground")}>
                <span aria-hidden className={cn("size-1.5 rounded-full", toneClasses[status.tone].dot)} />
                {status.word}
              </span>
            </Tip>
            <Tip label="Sync with GitHub now">
              <Button type="button" variant="ghost" size="icon-sm" aria-label="Sync with GitHub now" aria-busy={syncing || undefined} disabled={syncing} onClick={onSync}>
                <ArrowsClockwise className={cn(syncing && "animate-spin")} aria-hidden />
              </Button>
            </Tip>
          </div>
        )}
      </div>
    </div>
  )
}

/** One dot and one word for how the last sync went. "Synced" appears only when nothing went wrong; the detail waits in the tooltip. */
function syncStatus({ syncing, warnings, failure, retryAfter, syncError, lastSyncedAt }: { syncing: boolean; warnings: string[]; failure: string; retryAfter?: number; syncError?: string; lastSyncedAt?: number }): { tone: Tone; word: string; tip?: string } {
  if (syncing) return { tone: "info", word: "Syncing…" }
  if (githubUnreadable(warnings)) return { tone: "warn", word: "GitHub not read", tip: warnings.join(" ") }
  if (failure) return { tone: "warn", word: "Sync failed", tip: failure }
  if (retryAfter) return { tone: "warn", word: `Paused until ${new Date(retryAfter * 1000).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}`, tip: "GitHub asked us to wait before the next sync." }
  if (warnings.length > 0) return { tone: "warn", word: "Sync warning", tip: warnings.join(" ") }
  if (syncError) return { tone: "warn", word: "Sync problem", tip: syncError }
  if (lastSyncedAt) return { tone: "neutral", word: `Synced ${formatAgo(lastSyncedAt)}` }
  return { tone: "neutral", word: "Not synced yet" }
}
