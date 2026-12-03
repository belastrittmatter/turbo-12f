import { ArrowCounterClockwise, CheckCircle, PaperPlaneTilt, Trash, X } from "@phosphor-icons/react"
import { useId, useState } from "react"

import type { Form } from "@/api/client"
import type { MockUIComment } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Textarea } from "@/components/optics/textarea"
import { formatTime } from "@/lib/format"
import { cn } from "@/lib/utils"

function commentStatus(c: MockUIComment): { label: string; variant: "outline" | "secondary" | "default" } {
  if (c.resolved) return { label: "Resolved", variant: "secondary" }
  if (c.addressed) return { label: `Redrawn in turn ${c.addressed}`, variant: "default" }
  if (c.submitted) return { label: "Sent to the factory", variant: "secondary" }
  return { label: "Not sent yet", variant: "outline" }
}

export type DraftPin = { label: string }

export function CommentsPanel({
  id,
  comments,
  activeScreenId,
  activeId,
  screenName,
  draft,
  draftNote,
  disabled,
  run,
  onDraftNote,
  onAddDraft,
  onCancelDraft,
  onFocus,
  onSendFeedback,
  onHide,
}: {
  id: string
  comments: MockUIComment[]
  activeScreenId: string
  activeId: string
  screenName: (screenId: string) => string
  draft: DraftPin | null
  draftNote: string
  disabled: boolean
  run: (path: string, form?: Form, notice?: string) => Promise<boolean>
  onDraftNote: (note: string) => void
  onAddDraft: () => void
  onCancelDraft: () => void
  onFocus: (c: MockUIComment) => void
  onSendFeedback: (text: string) => void
  onHide: () => void
}) {
  const [note, setNote] = useState("")
  const wholeMockHintId = useId()
  const unsent = comments.filter((c) => !c.resolved && !c.submitted)
  return (
    <aside aria-label="Comments" className="flex max-h-[45vh] w-full shrink-0 flex-col border-t lg:max-h-none lg:w-80 lg:border-t-0 lg:border-l">
      <div className="flex h-12 shrink-0 items-center justify-between gap-2 border-b px-4">
        <h3 className="flex items-center gap-2 text-sm font-medium">
          Comments <Badge variant="secondary">{comments.length}</Badge>
        </h3>
        <div className="flex items-center gap-1">
          {unsent.length > 0 && (
            <Button
              type="button"
              size="sm"
              disabled={disabled}
              onClick={() => void run(`/api/c/${id}/mock-ui/comments/send`, {}, "Comments sent. The factory is redrawing the mock.")}
            >
              <PaperPlaneTilt aria-hidden /> Send {unsent.length} to factory
            </Button>
          )}
          <Button type="button" size="icon-sm" variant="ghost" aria-label="Hide comments" onClick={onHide}>
            <X aria-hidden />
          </Button>
        </div>
      </div>

      <div className="min-h-0 flex-1 space-y-3 overflow-y-auto p-4">
        {draft && (
          <form
            aria-label="New comment"
            className="space-y-2 border-l-2 border-primary pl-3"
            onSubmit={(e) => {
              e.preventDefault()
              onAddDraft()
            }}
          >
            <p className="text-muted-foreground truncate text-xs">{draft.label ? `On “${draft.label}”` : "New pin"}</p>
            <Textarea
              autoFocus
              value={draftNote}
              onChange={(e) => onDraftNote(e.target.value)}
              placeholder="What should change here?"
              aria-label="Comment"
              maxLength={1000}
              onKeyDown={(e) => {
                if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
                  e.preventDefault()
                  onAddDraft()
                }
              }}
            />
            <div className="flex justify-end gap-2">
              <Button type="button" size="sm" variant="ghost" onClick={onCancelDraft}>
                Cancel
              </Button>
              <Button type="submit" size="sm" disabled={disabled || !draftNote.trim()}>
                Add comment
              </Button>
            </div>
          </form>
        )}

        {comments.length === 0 && !draft && <p className="text-muted-foreground text-sm text-pretty">Click the page to drop a pin. Your comments appear here.</p>}

        <ul className="divide-y">
          {comments.map((c) => {
            const status = commentStatus(c)
            return (
              <li key={c.id} id={`mock-comment-${c.id}`} className={cn("py-3 text-sm first:pt-0", c.resolved && "opacity-60", activeId === c.id && "bg-accent/40 -mx-2 px-2")}>
                <button type="button" className="flex w-full items-start gap-2.5 text-left" onClick={() => onFocus(c)} aria-label={`Show comment ${c.n}`}>
                  <span className={cn("grid size-5 shrink-0 place-items-center rounded-full text-[0.65rem] font-bold text-background", c.resolved ? "bg-muted-foreground" : "bg-primary")}>
                    {c.n}
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block text-pretty break-words whitespace-pre-wrap">{c.note}</span>
                    <span className="text-muted-foreground mt-1 block text-xs">
                      {c.screen !== activeScreenId ? `${screenName(c.screen)} · ` : ""}
                      {c.device} · {c.by.split("@")[0]} · {formatTime(c.at)}
                    </span>
                  </span>
                </button>
                <div className="mt-2 flex items-center justify-between gap-2 pl-7">
                  <Badge variant={status.variant}>{status.label}</Badge>
                  <span className="flex items-center gap-1">
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      disabled={disabled}
                      onClick={() => void run(`/api/c/${id}/mock-ui/comments/${c.id}/resolve`, { resolved: c.resolved ? "0" : "1" })}
                    >
                      {c.resolved ? <ArrowCounterClockwise aria-hidden /> : <CheckCircle aria-hidden />} {c.resolved ? "Reopen" : "Resolve"}
                    </Button>
                    <Button
                      type="button"
                      size="icon-sm"
                      variant="ghost"
                      aria-label={`Delete comment ${c.n}`}
                      disabled={disabled}
                      onClick={() => void run(`/api/c/${id}/mock-ui/comments/${c.id}/delete`)}
                    >
                      <Trash aria-hidden />
                    </Button>
                  </span>
                </div>
              </li>
            )
          })}
        </ul>
      </div>

      <form
        className="space-y-2 border-t p-3"
        onSubmit={(e) => {
          e.preventDefault()
          const trimmed = note.trim()
          if (!trimmed || disabled) return
          onSendFeedback(/^update the mock ui:/i.test(trimmed) ? trimmed : `Update the mock UI: ${trimmed}`)
          setNote("")
        }}
      >
        <p id={wholeMockHintId} className="text-muted-foreground text-[0.7rem] leading-snug text-pretty">
          Reference images pasted in chat guide layout, colors, and copy; the wireframe preview uses placeholder plates.
        </p>
        <div className="flex items-center gap-2">
          <Input
            value={note}
            onChange={(e) => setNote(e.target.value)}
            disabled={disabled}
            placeholder="Describe a change for the whole mock…"
            aria-label="Change for the whole mock"
            aria-describedby={wholeMockHintId}
            className="h-8 flex-1 text-xs"
          />
          <Button type="submit" size="sm" variant="outline" disabled={disabled || !note.trim()}>
            Send
          </Button>
        </div>
      </form>
    </aside>
  )
}
