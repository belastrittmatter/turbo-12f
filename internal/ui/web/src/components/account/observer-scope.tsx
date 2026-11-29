import { useMemo, useState } from "react"

import { setObserver } from "@/api/observer"
import type { ObserverPage } from "@/api/types"
import { Button } from "@/components/optics/button"
import { toast } from "@/components/optics/sonner"
import { Chips, SearchInput } from "@/components/ui-kit"
import { matches } from "@/lib/format"
import { plainTitle } from "@/lib/text"
import { cn } from "@/lib/utils"

type ConvFilter = "active" | "all" | "done"

const toggleItem = (list: string[], id: string) => (list.includes(id) ? list.filter((x) => x !== id) : [...list, id])

function Pick({ checked, disabled, onChange, children, className }: { checked: boolean; disabled: boolean; onChange: () => void; children: React.ReactNode; className?: string }) {
  return (
    <label className={cn("flex items-start gap-3 rounded-md px-2 py-1.5 text-sm", disabled ? "opacity-80" : "hover:bg-accent/60 cursor-pointer", className)}>
      <input type="checkbox" checked={checked} disabled={disabled} onChange={onChange} className="accent-primary mt-0.5 size-4 shrink-0 rounded" />
      <span className="min-w-0 flex-1">{children}</span>
    </label>
  )
}

/** Pick what Observer watches: whole projects, or single conversations. Nothing is saved until Apply. */
export function ObserverScope({ observer, operator, onClose }: { observer: ObserverPage; operator: boolean; onClose: () => void }) {
  const [draftProjects, setDraftProjects] = useState<string[] | null>(null)
  const [draftConvs, setDraftConvs] = useState<string[] | null>(null)
  const [convFilter, setConvFilter] = useState<ConvFilter>("active")
  const [convQuery, setConvQuery] = useState("")
  const [saving, setSaving] = useState(false)

  const selectedProjects = draftProjects ?? observer.projects ?? []
  const selectedConvs = draftConvs ?? observer.conversations ?? []
  const availableProjects = observer.availableProjects ?? []
  const availableConvs = observer.availableConversations

  const filteredConvs = useMemo(
    () =>
      (availableConvs ?? []).filter((c) => {
        if (convFilter === "active" && c.done) return false
        if (convFilter === "done" && !c.done) return false
        return matches(convQuery, plainTitle(c.title), c.id, c.project ?? "", c.state)
      }),
    [availableConvs, convFilter, convQuery],
  )

  const hasDraft = draftProjects !== null || draftConvs !== null
  const totalSelected = selectedProjects.length + selectedConvs.length
  const unchanged = !hasDraft && (observer.on ? totalSelected > 0 : totalSelected === 0)

  const apply = async () => {
    if (!operator) return
    setSaving(true)
    try {
      if (totalSelected === 0) {
        await setObserver(false)
        toast.success("Observer turned off.")
      } else {
        await setObserver(true, { projects: selectedProjects, conversations: selectedConvs })
        toast.success("Observer scope updated.")
      }
      setDraftProjects(null)
      setDraftConvs(null)
      onClose()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Couldn't update what Observer watches.")
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="grid gap-4 border-t pt-4">
      <div className="grid gap-6 lg:grid-cols-2 lg:gap-8">
        <div className="grid content-start gap-2">
          <div className="flex items-center justify-between gap-2">
            <h3 className="text-sm font-medium">
              Projects <span className="text-muted-foreground font-normal tabular-nums">{selectedProjects.length} of {availableProjects.length}</span>
            </h3>
            {operator && availableProjects.length > 0 && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                disabled={saving}
                onClick={() => {
                  setDraftProjects([...availableProjects])
                  if (draftConvs === null) setDraftConvs([...(observer.conversations ?? [])])
                }}
              >
                Select all
              </Button>
            )}
          </div>
          {availableProjects.length === 0 ? (
            <p className="text-muted-foreground text-sm">No active projects yet. Connect one from the sidebar.</p>
          ) : (
            <ul className="-mx-2 grid max-h-64 content-start overflow-y-auto">
              {availableProjects.map((p) => (
                <li key={p}>
                  <Pick
                    checked={selectedProjects.includes(p)}
                    disabled={!operator || saving}
                    onChange={() => {
                      setDraftProjects(toggleItem(selectedProjects, p))
                      if (draftConvs === null) setDraftConvs(selectedConvs)
                    }}
                  >
                    <span className="block truncate font-medium">{p}</span>
                  </Pick>
                </li>
              ))}
            </ul>
          )}
        </div>

        <div className="grid content-start gap-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-sm font-medium">
              Single conversations <span className="text-muted-foreground font-normal tabular-nums">{selectedConvs.length} chosen</span>
            </h3>
            <Chips
              label="Conversation status"
              value={convFilter}
              onChange={setConvFilter}
              options={[
                { value: "active", label: "Active" },
                { value: "all", label: "All" },
                { value: "done", label: "Finished" },
              ]}
            />
          </div>
          {(availableConvs ?? []).length > 0 && <SearchInput value={convQuery} onChange={setConvQuery} label="Filter conversations" placeholder="Filter conversations…" />}
          {filteredConvs.length === 0 ? (
            <p className="text-muted-foreground py-3 text-sm">No matching conversations.</p>
          ) : (
            <ul className="-mx-2 grid max-h-64 content-start overflow-y-auto">
              {filteredConvs.map((c) => (
                <li key={c.id}>
                  <Pick
                    checked={selectedConvs.includes(c.id)}
                    disabled={!operator || saving}
                    onChange={() => {
                      setDraftConvs(toggleItem(selectedConvs, c.id))
                      if (draftProjects === null) setDraftProjects(selectedProjects)
                    }}
                  >
                    <span className="block truncate font-medium">{plainTitle(c.title)}</span>
                    <span className="text-muted-foreground block truncate text-xs">{[c.project, c.state].filter(Boolean).join(", ")}</span>
                  </Pick>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>

      {operator ? (
        <div className="flex flex-wrap items-center justify-between gap-3 border-t pt-4">
          <p className="text-muted-foreground text-sm tabular-nums">
            {totalSelected === 0
              ? observer.on
                ? "Nothing chosen. Saving turns Observer off."
                : "Nothing chosen yet. Pick projects or conversations to start."
              : `${selectedProjects.length} ${selectedProjects.length === 1 ? "project" : "projects"} and ${selectedConvs.length} ${selectedConvs.length === 1 ? "conversation" : "conversations"} chosen`}
          </p>
          <div className="flex items-center gap-2">
            {totalSelected > 0 && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                disabled={saving}
                onClick={() => {
                  setDraftProjects([])
                  setDraftConvs([])
                }}
              >
                Clear all
              </Button>
            )}
            {hasDraft && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                disabled={saving}
                onClick={() => {
                  setDraftProjects(null)
                  setDraftConvs(null)
                }}
              >
                Undo changes
              </Button>
            )}
            <Button type="button" size="sm" disabled={saving || unchanged} onClick={() => void apply()}>
              {!observer.on ? "Start watching" : totalSelected === 0 ? "Turn off Observer" : "Save what it watches"}
            </Button>
          </div>
        </div>
      ) : (
        <p className="text-muted-foreground text-sm">Only an Operator can change what Observer watches.</p>
      )}
    </div>
  )
}
