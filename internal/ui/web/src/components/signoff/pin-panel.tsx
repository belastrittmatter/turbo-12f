import { GithubLogo, Trash, X } from "@phosphor-icons/react"
import { useState, type KeyboardEvent, type SyntheticEvent } from "react"
import { Link } from "react-router"

import { api, ApiError } from "@/api/client"
import type { BoardTicketKind } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Spinner } from "@/components/optics/spinner"
import { Textarea } from "@/components/optics/textarea"
import { Chips } from "@/components/ui-kit"
import { ticketKinds, type BoardMutation } from "@/lib/board"
import { formatNumber } from "@/lib/format"
import { cn } from "@/lib/utils"
import { projectApi } from "@/pages/project/shared"
import { annotatedShot } from "./annotate"
import { evidenceUrl, pairTitle, type Pair, type Side } from "./pairs"
import { issueBody, issueTitle, type Pin } from "./pins"

export type Draft = { side: Side; x: number; y: number }

type Filed = { text: string; url: string; attached: Side[]; warnings: string[] }

/** The issue being written: the comments it was started from stay the comments it files, whatever happens to the list meanwhile. */
type Compose = { title: string; body: string; kind: BoardTicketKind; pins: Pin[] }

const absolute = (path: string) => new URL(path, window.location.origin).href

/**
 * The comments on a pair of screenshots, in the shape of the Mock UI viewer's panel: a numbered pin, its words, and what
 * became of it. Ticked comments become one issue in the project's board.
 */
export function PinPanel({
  id,
  project,
  pair,
  pins,
  activeId,
  draft,
  draftNote,
  onDraftNote,
  onAddDraft,
  onCancelDraft,
  onFocus,
  onDelete,
  onFiled,
  onHide,
}: {
  id: string
  project: string
  pair: Pair
  pins: Pin[]
  activeId: string
  draft: Draft | null
  draftNote: string
  onDraftNote: (note: string) => void
  onAddDraft: () => void
  onCancelDraft: () => void
  onFocus: (pin: Pin) => void
  onDelete: (pin: Pin) => void
  onFiled: (ids: string[], issue: NonNullable<Pin["issue"]>) => void
  onHide: () => void
}) {
  const [skipped, setSkipped] = useState<Set<string>>(() => new Set())
  const [compose, setCompose] = useState<Compose | null>(null)
  const [working, setWorking] = useState(false)
  const [error, setError] = useState("")
  const [filed, setFiled] = useState<Filed | null>(null)
  const open = pins.filter((c) => !c.issue)
  const ticked = open.filter((c) => !skipped.has(c.id))

  const toggle = (c: Pin) =>
    setSkipped((s) => {
      const next = new Set(s)
      if (!next.delete(c.id)) next.add(c.id)
      return next
    })

  const startCompose = () => {
    const links = { before: absolute(evidenceUrl(id, pair.before)), after: absolute(evidenceUrl(id, pair.after)) }
    setError("")
    setFiled(null)
    setCompose({ title: issueTitle(pair, ticked), body: issueBody(pair, ticked, links), kind: "feedback", pins: ticked })
  }

  const onComposeKey = (e: KeyboardEvent<HTMLFormElement>) => {
    if (e.key === "Escape" && !working) {
      e.preventDefault()
      e.stopPropagation()
      setCompose(null)
    } else if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) void submit(e)
  }

  const submit = async (e: SyntheticEvent) => {
    e.preventDefault()
    if (!compose || working) return
    if (compose.title.trim() === "") {
      setError("Give the issue a title.")
      return
    }
    setWorking(true)
    setError("")
    try {
      const form = new FormData()
      form.set("title", compose.title)
      form.set("body", compose.body)
      form.set("kind", compose.kind)
      const attached: Side[] = []
      const warnings: string[] = []
      for (const side of ["before", "after"] as const) {
        const here = compose.pins.filter((c) => c.side === side)
        if (here.length === 0) continue
        const file = await annotatedShot(evidenceUrl(id, pair[side]), here, `${pairTitle(pair)}, ${side}`.replace(/[^\w.-]+/g, "-"))
        if (file) {
          form.append("images", file, file.name)
          attached.push(side)
        } else warnings.push(`The ${side} screenshot could not be attached. The issue links to the saved file instead.`)
      }
      const result = await api.post<BoardMutation>(projectApi(project, "board/issues"), form)
      const gh = result.issue.github
      onFiled(
        compose.pins.map((c) => c.id),
        { number: gh?.number ?? result.issue.number, url: gh?.url ?? "" },
      )
      setFiled({
        text: gh ? `Issue #${gh.number} opened in ${gh.repository}.` : `Added to the board as #${result.issue.number}. This project has no GitHub repository, so it stays on the board.`,
        url: gh?.url ?? "",
        attached,
        warnings: [...warnings, ...result.warnings],
      })
      setCompose(null)
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "The issue was not created. Try again.")
    } finally {
      setWorking(false)
    }
  }

  return (
    <aside aria-label="Comments" className="flex max-h-[45vh] w-full shrink-0 flex-col border-t lg:max-h-none lg:w-80 lg:border-t-0 lg:border-l">
      <div className="flex h-12 shrink-0 items-center justify-between gap-2 border-b px-4">
        <h3 className="flex items-center gap-2 text-sm font-medium">
          Comments <Badge variant="secondary">{pins.length}</Badge>
        </h3>
        <Button type="button" size="icon-sm" variant="ghost" aria-label="Hide comments" onClick={onHide}>
          <X aria-hidden />
        </Button>
      </div>

      <div className="min-h-0 flex-1 space-y-3 overflow-y-auto p-4">
        {draft && (
          <form
            aria-label="New comment"
            className="border-primary space-y-2 border-l-2 pl-3"
            onSubmit={(e) => {
              e.preventDefault()
              onAddDraft()
            }}
          >
            <p className="text-muted-foreground truncate text-xs">New pin on the {draft.side} screenshot</p>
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
              <Button type="submit" size="sm" disabled={!draftNote.trim()}>
                Add comment
              </Button>
            </div>
          </form>
        )}

        {pins.length === 0 && !draft && <p className="text-muted-foreground text-sm text-pretty">Turn on Comment, then click a screenshot to drop a pin. Your comments appear here.</p>}

        <ul className="divide-y">
          {pins.map((c) => (
            <li key={c.id} id={`pin-row-${c.id}`} className={cn("py-3 text-sm first:pt-0", activeId === c.id && "bg-accent/40 -mx-2 px-2")}>
              <div className="flex items-start gap-2.5">
                {!c.issue && (
                  <input
                    type="checkbox"
                    className="accent-primary mt-0.5 size-4 shrink-0"
                    checked={!skipped.has(c.id)}
                    onChange={() => toggle(c)}
                    aria-label={`Include comment ${c.n} in the issue`}
                    disabled={working || compose !== null}
                  />
                )}
                <button type="button" className="flex min-w-0 flex-1 items-start gap-2.5 text-left" onClick={() => onFocus(c)} aria-label={`Show comment ${c.n} on the ${c.side} screenshot`}>
                  <span className="bg-primary text-background grid size-5 shrink-0 place-items-center rounded-full text-[0.65rem] font-bold">{c.n}</span>
                  <span className="min-w-0 flex-1">
                    <span className="block text-pretty break-words whitespace-pre-wrap">{c.note}</span>
                    <span className="text-muted-foreground mt-1 block text-xs">
                      {c.side === "before" ? "Before" : "After"} · {formatNumber(Math.round(c.x))}, {formatNumber(Math.round(c.y))}
                    </span>
                  </span>
                </button>
              </div>
              <div className="mt-2 flex items-center justify-between gap-2 pl-7">
                {c.issue ? (
                  c.issue.url ? (
                    <Badge variant="secondary" render={<a href={c.issue.url} target="_blank" rel="noopener noreferrer" />}>
                      Issue #{c.issue.number}
                    </Badge>
                  ) : (
                    <Badge variant="secondary">Board #{c.issue.number}</Badge>
                  )
                ) : (
                  <span />
                )}
                <Button type="button" size="icon-sm" variant="ghost" aria-label={`Delete comment ${c.n}`} disabled={working || compose !== null} onClick={() => onDelete(c)}>
                  <Trash aria-hidden />
                </Button>
              </div>
            </li>
          ))}
        </ul>

        {filed && (
          <div role="status" className="space-y-1 rounded-lg border p-3 text-sm">
            <p className="text-pretty">{filed.text}</p>
            {filed.attached.length > 0 && <p className="text-muted-foreground text-xs text-pretty">Attached: the {filed.attached.join(" and ")} screenshot with your pins marked.</p>}
            {filed.url ? (
              <a href={filed.url} target="_blank" rel="noopener noreferrer" className="text-primary text-xs underline underline-offset-2">
                Open the issue
              </a>
            ) : (
              <Link to={`/p/${encodeURIComponent(project)}/board`} className="text-primary text-xs underline underline-offset-2">
                Open the board
              </Link>
            )}
            {filed.warnings.map((w) => (
              <p key={w} className="text-warning text-xs text-pretty">
                {w}
              </p>
            ))}
          </div>
        )}
      </div>

      <div className="space-y-2 border-t p-3">
        {compose ? (
          <form aria-label="New issue" onSubmit={(e) => void submit(e)} className="space-y-2" onKeyDown={onComposeKey}>
            <Input aria-label="Issue title" value={compose.title} onChange={(e) => setCompose({ ...compose, title: e.target.value })} maxLength={200} disabled={working} className="h-8 text-xs" />
            <Textarea aria-label="Issue details" value={compose.body} onChange={(e) => setCompose({ ...compose, body: e.target.value })} rows={5} disabled={working} className="max-h-40 font-mono text-xs" />
            <Chips label="Kind" value={compose.kind} onChange={(kind) => setCompose({ ...compose, kind })} options={ticketKinds.map((k) => ({ value: k.value, label: k.label }))} />
            {error && (
              <p role="alert" className="text-destructive text-xs text-pretty">
                {error}
              </p>
            )}
            <div className="flex justify-end gap-2">
              <Button type="button" size="sm" variant="ghost" disabled={working} onClick={() => setCompose(null)}>
                Cancel
              </Button>
              <Button type="submit" size="sm" disabled={working}>
                {working ? <Spinner size="size-3.5" aria-hidden /> : <GithubLogo aria-hidden />} Create issue
              </Button>
            </div>
          </form>
        ) : project ? (
          <>
            {error && (
              <p role="alert" className="text-destructive text-xs text-pretty">
                {error}
              </p>
            )}
            <Button type="button" size="sm" className="w-full" disabled={ticked.length === 0} onClick={startCompose}>
              <GithubLogo aria-hidden /> {ticked.length > 1 ? `Create issue from ${ticked.length} comments` : "Create issue"}
            </Button>
            <p className="text-muted-foreground text-xs text-pretty">Comments stay in this window until you turn them into an issue.</p>
          </>
        ) : (
          <p className="text-muted-foreground text-xs text-pretty">Comments stay in this window. This request has no project to file an issue in.</p>
        )}
      </div>
    </aside>
  )
}
