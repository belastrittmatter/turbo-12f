import { ArrowSquareOut, ArrowRight, Check, CheckCircle, CircleNotch, GitPullRequest, GithubLogo, PencilSimple, PaperPlaneTilt, WarningCircle, XCircle } from "@phosphor-icons/react"
import { useCallback, useEffect, useState, type KeyboardEvent, type ReactNode, type SyntheticEvent } from "react"

import { api, ApiError } from "@/api/client"
import type { BoardAssignee, BoardCard, BoardColumnId, BoardIssuePage } from "@/api/types"
import { useCan } from "@/components/connect-gate"
import { AssigneeSelect } from "@/components/board/assignee-select"
import { cardState, type BoardView } from "@/components/board/card-state"
import { ConfidenceMeter } from "@/components/board/confidence-meter"
import { LabelEditor } from "@/components/board/label-editor"
import { ImagePreviewDialog, type PreviewImage } from "@/components/image-attachments"
import { RolePips } from "@/components/kanban/pips"
import { RunPanel } from "@/components/kanban/run-panel"
import { Markdown } from "@/components/markdown"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { Sheet, SheetDescription, SheetHeader, SheetPopup, SheetTitle } from "@/components/optics/sheet"
import { Skeleton } from "@/components/optics/skeleton"
import { toast } from "@/components/optics/sonner"
import { Textarea } from "@/components/optics/textarea"
import { Outcome } from "@/components/project/outcome"
import { columnOrder, confidenceLabels, isFactoryLabel, kindOf, safeGitHubURL, visibleLabels, type BoardMutation } from "@/lib/board"
import { formatAgo } from "@/lib/format"
import { projectApi } from "@/pages/project/shared"
import { PersonAvatar } from "@/components/avatar"
import { PersonLink } from "@/components/person/person-link"
import { Tip } from "@/components/optics/tooltip"

const columnNames: Record<BoardColumnId, string> = { backlog: "Backlog", implement: "Implement", verify: "Verify", done: "Done" }

function CheckRow({ name, state, url }: { name: string; state: string; url?: string }) {
  const icon =
    state === "passed" ? (
      <CheckCircle className="text-success size-4" weight="fill" aria-label="passed" />
    ) : state === "failed" ? (
      <XCircle className="text-danger size-4" weight="fill" aria-label="failed" />
    ) : (
      <CircleNotch className="text-muted-foreground size-4" aria-label="pending" />
    )
  const link = safeGitHubURL(url)
  return (
    <li className="flex items-center gap-2 py-1 text-sm">
      {icon}
      <span className="min-w-0 flex-1 truncate">{name}</span>
      {url && (
        <a href={link ?? url} target="_blank" rel="noreferrer" aria-label={`Open ${name}`} className="text-muted-foreground hover:text-foreground">
          <ArrowSquareOut className="size-3.5" aria-hidden />
        </a>
      )}
    </li>
  )
}

function Block({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="space-y-2">
      <h3 className="text-sm font-semibold">{title}</h3>
      {children}
    </section>
  )
}

type Props = {
  project: string
  issueId: string | null
  /** The card as the board shows it now: the run behind it moves faster than the ticket's own page is read. */
  summary: BoardCard | null
  view: BoardView
  detailed: boolean
  assignees: BoardAssignee[]
  knownLabels: string[]
  canEdit: boolean
  canCreate: boolean
  repository: string
  onStart: (card: BoardCard) => void
  onClose: () => void
  onChanged: (result?: BoardMutation) => void
}

/** A ticket opened beside the board: what it says, how its run stands and what it asks of the viewer, and the talk about it. */
export function TicketSheet({ project, issueId, summary, view, detailed, assignees, knownLabels, canEdit, canCreate, repository, onStart, onClose, onChanged }: Props) {
  const can = useCan().startConversation
  const [page, setPage] = useState<BoardIssuePage | null>(null)
  const [error, setError] = useState<ApiError | null>(null)
  const [editing, setEditing] = useState(false)
  const [saving, setSaving] = useState(false)
  const [formError, setFormError] = useState("")
  const [title, setTitle] = useState("")
  const [body, setBody] = useState("")
  const [labels, setLabels] = useState<string[]>([])
  const [prUrl, setPrUrl] = useState("")
  const [comment, setComment] = useState("")
  const [preview, setPreview] = useState<PreviewImage | null>(null)
  const [tick, setTick] = useState(0)
  const client = view === "client"

  useEffect(() => {
    if (!issueId) return
    const ctl = new AbortController()
    api.get<BoardIssuePage>(projectApi(project, `board/issues/${encodeURIComponent(issueId)}`), ctl.signal).then(
      (p) => {
        setPage(p)
        setError(null)
      },
      (err: unknown) => {
        if (ctl.signal.aborted) return
        setError(err instanceof ApiError ? err : new ApiError(0, "Something went wrong. Try again."))
      },
    )
    return () => ctl.abort()
  }, [project, issueId, tick])

  useEffect(() => {
    setPage(null)
    setError(null)
    setEditing(false)
    setFormError("")
    setComment("")
  }, [issueId])

  const reload = useCallback(() => setTick((n) => n + 1), [])
  const changed = useCallback(() => {
    reload()
    onChanged()
  }, [reload, onChanged])

  const act = async (form: Record<string, string>, success?: string) => {
    if (!issueId) return false
    setSaving(true)
    setFormError("")
    try {
      const result = await api.post<BoardMutation>(projectApi(project, `board/issues/${encodeURIComponent(issueId)}`), form)
      if (success) toast.success(success)
      onChanged(result)
      reload()
      return true
    } catch (err) {
      setFormError(err instanceof ApiError ? err.message : "The change was not saved. Try again.")
      return false
    } finally {
      setSaving(false)
    }
  }

  const send = async (e?: SyntheticEvent) => {
    e?.preventDefault()
    if (!issueId || comment.trim() === "") return
    setSaving(true)
    setFormError("")
    try {
      const result = await api.post<BoardMutation>(projectApi(project, `board/issues/${encodeURIComponent(issueId)}/comments`), { text: comment })
      for (const w of result.warnings) toast.error(w)
      setComment("")
      reload()
    } catch (err) {
      setFormError(err instanceof ApiError ? err.message : "The comment was not sent. Try again.")
    } finally {
      setSaving(false)
    }
  }

  const onCommentKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) void send()
  }

  const startEdit = () => {
    if (!page) return
    setTitle(page.card.title)
    setBody(page.body)
    setLabels(page.card.labels.filter((l) => !isFactoryLabel(l)))
    setPrUrl(page.card.prUrl ?? "")
    setFormError("")
    setEditing(true)
  }

  const save = async (e: SyntheticEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (title.trim() === "") {
      setFormError("A title cannot be empty.")
      return
    }
    const kept = page?.card.labels.filter(isFactoryLabel) ?? []
    if (await act({ action: "edit", title, body, labels: [...labels, ...kept].join(","), prUrl }, "Saved.")) setEditing(false)
  }

  const card = page?.card
  const live: BoardCard | undefined = card ? { ...card, run: summary?.run, requestId: summary?.requestId ?? card.requestId } : undefined
  const github = card?.github ? safeGitHubURL(card.github.url) : undefined
  const editable = canEdit && page?.canEdit
  const kind = card ? kindOf(card.labels) : null
  const state = live ? cardState(live, view) : null
  const comments = page?.comments ?? []
  const images = page?.images ?? []

  return (
    <>
      <Sheet open={issueId !== null} onOpenChange={(open) => !open && onClose()}>
        <SheetPopup className="w-full overflow-y-auto sm:max-w-xl" aria-label="Ticket details">
          <SheetHeader className="pr-12">
            {card ? (
              <>
                <p className="text-muted-foreground flex flex-wrap items-center gap-1.5 text-xs">
                  <span className="tabular-nums">#{card.number}</span>
                  {kind && (
                    <Badge variant="outline" className="h-4 px-1.5 text-[0.65rem]">
                      {kind}
                    </Badge>
                  )}
                  <Badge variant="outline" className="h-4 px-1.5 text-[0.65rem]">
                    {columnNames[card.column]}
                  </Badge>
                  {card.github && github && (
                    <a href={github} target="_blank" rel="noreferrer" className="hover:text-foreground inline-flex items-center gap-1 underline-offset-2 hover:underline">
                      <GithubLogo className="size-3.5" weight="fill" aria-hidden /> {card.github.repository}#{card.github.number}
                    </a>
                  )}
                  <span>filed {formatAgo(card.createdAt)}</span>
                </p>
                <SheetTitle className="text-xl leading-tight font-semibold tracking-tight text-pretty">{card.title}</SheetTitle>
                <SheetDescription className="sr-only">What this ticket says, how far its run has got, what it needs from you, and the comments on it.</SheetDescription>
              </>
            ) : (
              <>
                <SheetTitle>Ticket</SheetTitle>
                <SheetDescription className="sr-only">Loading the ticket.</SheetDescription>
              </>
            )}
          </SheetHeader>
          <div className="space-y-6 px-4 pb-8">
            {error && (
              <Alert variant="destructive">
                <WarningCircle aria-hidden />
                <AlertDescription>{error.status === 404 ? "This ticket no longer exists." : error.message}</AlertDescription>
              </Alert>
            )}
            {!page && !error && (
              <div className="space-y-3" aria-busy="true" aria-label="Loading">
                <Skeleton className="h-8 w-2/3" />
                <Skeleton className="h-24 w-full" />
              </div>
            )}
            {page && card && live && state && (
              <>
                {formError && !editing && (
                  <Alert variant="destructive">
                    <AlertDescription>{formError}</AlertDescription>
                  </Alert>
                )}
                {card.syncError && !client && (
                  <Alert variant="destructive">
                    <WarningCircle aria-hidden />
                    <AlertDescription>GitHub did not take the latest change: {card.syncError}. The board retries on the next sync.</AlertDescription>
                  </Alert>
                )}

                <Block title={client ? "Where it stands" : "Status"}>
                  <Outcome tone={state.tone}>{state.label}</Outcome>
                  {live.run && card.column !== "done" && <RolePips run={live.run} />}
                  {live.requestId ? (
                    <RunPanel id={live.requestId} detailed={detailed} onChanged={changed} />
                  ) : card.column === "backlog" ? (
                    card.factory ? (
                      <p className="text-muted-foreground text-sm text-pretty">The factory opened this task and moves it along as it works.</p>
                    ) : canEdit ? (
                      <div className="grid gap-2">
                        <div className="flex flex-wrap items-center gap-3">
                          <Tip label={can.allowed ? undefined : can.reason}>
                            <Button type="button" disabled={saving || !can.allowed} focusableWhenDisabled={!can.allowed} onClick={() => onStart(live)}>
                              Start work <ArrowRight aria-hidden />
                            </Button>
                          </Tip>
                          <p className="text-muted-foreground text-sm text-pretty">Starts a conversation with the factory for this ticket.</p>
                        </div>
                        <div className="flex flex-wrap items-center gap-3">
                          {card.ready ? (
                            <Button type="button" variant="outline" disabled={saving} onClick={() => void act({ action: "ready", ready: "0" }, "Taken off the factory's list.")}>
                              Not ready
                            </Button>
                          ) : (
                            <Button type="button" variant="outline" disabled={saving} onClick={() => void act({ action: "ready", ready: "1" }, "Marked ready. The factory picks it up on its next pass.")}>
                              <Check aria-hidden /> Mark ready
                            </Button>
                          )}
                          <p className="text-muted-foreground text-sm text-pretty">
                            {card.ready ? "Ready for the factory: it starts a conversation for this ticket on its next pass." : "Hands this ticket to the factory, which starts it on its next pass."}
                          </p>
                        </div>
                      </div>
                    ) : (
                      <p className="text-muted-foreground text-sm text-pretty">{client ? "The team picks this up from its backlog. You will see it move here." : "Waiting for someone on the team to start it."}</p>
                    )
                  ) : null}
                </Block>

                {editing ? (
                  <form onSubmit={(e) => void save(e)} className="grid gap-3">
                    <div className="grid gap-1.5">
                      <Label htmlFor="ticket-title">Title</Label>
                      <Input id="ticket-title" value={title} onChange={(e) => setTitle(e.target.value)} maxLength={256} autoComplete="off" />
                    </div>
                    <div className="grid gap-1.5">
                      <Label htmlFor="ticket-body">Description</Label>
                      <Textarea id="ticket-body" value={body} onChange={(e) => setBody(e.target.value)} rows={6} />
                    </div>
                    <div className="grid gap-1.5">
                      <Label htmlFor="ticket-labels">Labels</Label>
                      <LabelEditor id="ticket-labels" value={labels} onChange={setLabels} suggestions={knownLabels} disabled={saving} />
                    </div>
                    {repository && (
                      <div className="grid gap-1.5">
                        <Label htmlFor="ticket-pr">Pull request</Label>
                        <Input id="ticket-pr" value={prUrl} onChange={(e) => setPrUrl(e.target.value)} placeholder={`https://github.com/${repository}/pull/123`} autoComplete="off" />
                      </div>
                    )}
                    {formError && (
                      <Alert variant="destructive">
                        <AlertDescription>{formError}</AlertDescription>
                      </Alert>
                    )}
                    <div className="flex justify-end gap-2">
                      <Button type="button" variant="outline" disabled={saving} onClick={() => setEditing(false)}>
                        Cancel
                      </Button>
                      <Button type="submit" disabled={saving}>
                        {saving ? "Saving…" : "Save changes"}
                      </Button>
                    </div>
                  </form>
                ) : (
                  <Block title="Description">
                    {page.body.trim() ? <Markdown className="text-sm">{page.body}</Markdown> : <p className="text-muted-foreground text-sm">No description yet.</p>}
                    {images.length > 0 && (
                      <ul className="flex flex-wrap gap-2" aria-label="Screenshots">
                        {images.map((im) => (
                          <li key={im.url}>
                            <button
                              type="button"
                              onClick={() => setPreview({ name: im.name, url: im.url, detail: im.mimeType })}
                              aria-label={`View ${im.name} full size`}
                              className="focus-visible:ring-ring bg-background block overflow-hidden rounded-lg border focus-visible:ring-2 focus-visible:outline-none"
                            >
                              <img src={im.url} alt={im.name} className="h-20 w-28 object-cover" />
                            </button>
                          </li>
                        ))}
                      </ul>
                    )}
                    {visibleLabels(card.labels).length > 0 && (
                      <ul className="flex flex-wrap gap-1" aria-label="Labels">
                        {visibleLabels(card.labels).map((l) => (
                          <li key={l}>
                            <Badge variant="secondary">{l}</Badge>
                          </li>
                        ))}
                      </ul>
                    )}
                    {editable && (
                      <Button type="button" variant="outline" size="sm" onClick={startEdit}>
                        <PencilSimple aria-hidden /> Edit
                      </Button>
                    )}
                  </Block>
                )}

                <Block title="Comments">
                  {comments.length === 0 ? (
                    <p className="text-muted-foreground text-sm">{client ? "No comments yet. Add anything the team should know." : "No comments yet."}</p>
                  ) : (
                    <ol className="space-y-3">
                      {comments.map((c) => (
                        <li key={c.id} className="text-sm">
                          <p className="text-muted-foreground flex items-center gap-1.5 text-xs">
                            {c.by.includes("@") && <PersonAvatar email={c.by} className="size-5 text-[0.6rem]" />}
                            <span>
                              <PersonLink email={c.by}>{c.by}</PersonLink> · {formatAgo(c.at)}
                              {c.mirrored && card.github ? " · also on GitHub" : ""}
                            </span>
                          </p>
                          <p className="text-pretty break-words whitespace-pre-wrap">{c.text}</p>
                        </li>
                      ))}
                    </ol>
                  )}
                  {canCreate && page.canCreate !== false && (
                    <form onSubmit={(e) => void send(e)} className="grid gap-2">
                      <Label htmlFor="ticket-comment" className="sr-only">
                        Add a comment
                      </Label>
                      <Textarea id="ticket-comment" value={comment} onChange={(e) => setComment(e.target.value)} onKeyDown={onCommentKey} rows={3} placeholder="Add a comment" />
                      <Button type="submit" size="sm" className="justify-self-end" disabled={saving || comment.trim() === ""}>
                        <PaperPlaneTilt aria-hidden /> Send comment
                      </Button>
                    </form>
                  )}
                </Block>

                {!client && (
                  <div className="grid gap-3 sm:grid-cols-2">
                    <div className="grid gap-1.5">
                      <Label>Assignee</Label>
                      <AssigneeSelect
                        value={card.assignee}
                        assignees={assignees}
                        label="Assignee"
                        disabled={!editable || saving}
                        onChange={(id) => void act({ action: "assign", assignee: id }, "Assignee changed.")}
                        className="w-full"
                      />
                    </div>
                    <div className="grid gap-1.5">
                      <Label>Column</Label>
                      <Select
                        value={card.column}
                        onValueChange={(v) => void act({ action: "move", column: String(v) }, `Moved to ${columnNames[String(v) as BoardColumnId]}.`)}
                        items={columnOrder.map((c) => ({ value: c, label: columnNames[c] }))}
                        disabled={!editable || saving}
                      >
                        <SelectTrigger aria-label="Column" className="w-full">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {columnOrder.map((c) => (
                            <SelectItem key={c} value={c}>
                              {columnNames[c]}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>
                  </div>
                )}

                {(page.pullRequest || card.prUrl) && !client && (
                  <Block title="Pull request">
                    {page.pullRequest ? (
                      <div className="space-y-2 rounded-lg border p-3">
                        <div className="flex flex-wrap items-center gap-2 text-sm">
                          <GitPullRequest className="size-4" aria-hidden />
                          <a href={safeGitHubURL(page.pullRequest.url) ?? "#"} target="_blank" rel="noreferrer" className="font-medium underline-offset-2 hover:underline">
                            Pull request #{page.pullRequest.number}
                          </a>
                          <Badge variant={page.pullRequest.merged ? "secondary" : "outline"}>{page.pullRequest.merged ? "merged" : page.pullRequest.draft ? "draft" : page.pullRequest.state}</Badge>
                        </div>
                        {page.pullRequest.checks.length > 0 ? (
                          <>
                            <p className="text-muted-foreground text-xs">
                              {page.pullRequest.checksPassed} of {page.pullRequest.checksTotal} status checks passing
                            </p>
                            <ul className="divide-y">
                              {page.pullRequest.checks.map((c) => (
                                <CheckRow key={`${c.name}-${c.state}`} {...c} />
                              ))}
                            </ul>
                          </>
                        ) : (
                          <p className="text-muted-foreground text-xs">No status checks reported yet.</p>
                        )}
                      </div>
                    ) : (
                      <p className="text-muted-foreground text-sm">The pull request could not be read from GitHub.</p>
                    )}
                  </Block>
                )}

                {detailed && !client && (
                  <>
                    <Block title="Confidence">
                      <div className="flex items-center gap-3">
                        <ConfidenceMeter value={card.confidence} />
                        <p className="text-sm">
                          {card.confidence} of 5 <span className="text-muted-foreground">· {confidenceLabels[card.confidence]}</span>
                        </p>
                      </div>
                      <ul className="divide-y rounded-lg border">
                        {page.confidenceParts.map((p) => (
                          <li key={p.name} className="grid grid-cols-[6.5rem_1fr_auto] items-center gap-3 px-3 py-2 text-sm">
                            <span>{p.name}</span>
                            <span className="text-muted-foreground text-xs text-pretty">{p.note}</span>
                            <span className="text-muted-foreground text-xs tabular-nums">
                              {p.points.toFixed(p.points % 1 === 0 ? 0 : 2)} / {p.max}
                            </span>
                          </li>
                        ))}
                      </ul>
                    </Block>
                    <Block title="History">
                      {page.history.length === 0 ? (
                        <p className="text-muted-foreground text-sm">Nothing recorded yet.</p>
                      ) : (
                        <ol className="space-y-2">
                          {page.history.map((h, i) => (
                            <li key={`${h.at}-${i}`} className="text-sm">
                              <span>{h.summary}</span>
                              <span className="text-muted-foreground block text-xs">
                                {h.by} · {formatAgo(h.at)}
                              </span>
                            </li>
                          ))}
                        </ol>
                      )}
                    </Block>
                  </>
                )}
              </>
            )}
          </div>
        </SheetPopup>
      </Sheet>
      <ImagePreviewDialog image={preview} onClose={() => setPreview(null)} />
    </>
  )
}
