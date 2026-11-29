import { ArrowSquareOut, CheckCircle, CircleNotch, GitPullRequest, GithubLogo, PencilSimple, WarningCircle, XCircle } from "@phosphor-icons/react"
import { useCallback, useEffect, useState, type SyntheticEvent } from "react"
import { Link } from "react-router"

import { api, ApiError } from "@/api/client"
import type { BoardAssignee, BoardColumnId, BoardIssuePage } from "@/api/types"
import { AssigneeSelect } from "@/components/board/assignee-select"
import { ConfidenceMeter } from "@/components/board/confidence-meter"
import { LabelEditor } from "@/components/board/label-editor"
import { Markdown } from "@/components/markdown"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { Sheet, SheetDescription, SheetHeader, SheetPopup, SheetTitle } from "@/components/optics/sheet"
import { Skeleton } from "@/components/optics/skeleton"
import { Textarea } from "@/components/optics/textarea"
import { toast } from "@/components/optics/sonner"
import { columnOrder, confidenceLabels, safeGitHubURL, type BoardMutation } from "@/lib/board"
import { formatAgo } from "@/lib/format"
import { cn } from "@/lib/utils"
import { projectApi } from "@/pages/project/shared"

const columnNames: Record<BoardColumnId, string> = { backlog: "Backlog", implement: "Implement", verify: "Verify", done: "Done" }

function CheckRow({ name, state, url }: { name: string; state: string; url?: string }) {
  const icon =
    state === "passed" ? (
      <CheckCircle className="size-4 text-success" weight="fill" aria-label="passed" />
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

function Block({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="space-y-2">
      <h3 className="text-sm font-semibold">{title}</h3>
      {children}
    </section>
  )
}

export function IssueDrawer({
  project,
  issueId,
  assignees,
  knownLabels,
  canEdit,
  repository,
  onClose,
  onChanged,
}: {
  project: string
  issueId: string | null
  assignees: BoardAssignee[]
  knownLabels: string[]
  canEdit: boolean
  repository: string
  onClose: () => void
  onChanged: (result?: BoardMutation) => void
}) {
  const [page, setPage] = useState<BoardIssuePage | null>(null)
  const [error, setError] = useState<ApiError | null>(null)
  const [editing, setEditing] = useState(false)
  const [saving, setSaving] = useState(false)
  const [formError, setFormError] = useState("")
  const [title, setTitle] = useState("")
  const [body, setBody] = useState("")
  const [labels, setLabels] = useState<string[]>([])
  const [prUrl, setPrUrl] = useState("")
  const [tick, setTick] = useState(0)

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
  }, [issueId])

  const reload = useCallback(() => setTick((n) => n + 1), [])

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

  const startEdit = () => {
    if (!page) return
    setTitle(page.card.title)
    setBody(page.body)
    setLabels(page.card.labels)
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
    if (await act({ action: "edit", title, body, labels: labels.join(","), prUrl }, "Saved.")) setEditing(false)
  }

  const card = page?.card
  const github = card?.github ? safeGitHubURL(card.github.url) : undefined
  const editable = canEdit && page?.canEdit

  return (
    <Sheet open={issueId !== null} onOpenChange={(open) => !open && onClose()}>
      <SheetPopup className="w-full overflow-y-auto sm:max-w-xl" aria-label="Issue details">
        <SheetHeader className="pr-12">
          {card ? (
            <>
              <p className="text-muted-foreground flex flex-wrap items-center gap-1.5 text-xs">
                <span className="tabular-nums">#{card.number}</span>
                <Badge variant="outline" className="h-4 px-1.5 text-[0.65rem]">
                  {columnNames[card.column]}
                </Badge>
                {card.github && github && (
                  <a href={github} target="_blank" rel="noreferrer" className="hover:text-foreground inline-flex items-center gap-1 underline-offset-2 hover:underline">
                    <GithubLogo className="size-3.5" weight="fill" aria-hidden /> {card.github.repository}#{card.github.number}
                  </a>
                )}
                <span>created {formatAgo(card.createdAt)}</span>
              </p>
              <SheetTitle className="text-xl leading-tight font-semibold tracking-tight text-pretty">{card.title}</SheetTitle>
              <SheetDescription className="sr-only">Details, confidence, linked conversation, pull request and history of this issue.</SheetDescription>
            </>
          ) : (
            <>
              <SheetTitle>Issue</SheetTitle>
              <SheetDescription className="sr-only">Loading the issue.</SheetDescription>
            </>
          )}
        </SheetHeader>
        <div className="space-y-6 px-4 pb-8">
          {error && (
            <Alert variant="destructive">
              <WarningCircle aria-hidden />
              <AlertDescription>{error.status === 404 ? "This issue no longer exists." : error.message}</AlertDescription>
            </Alert>
          )}
          {!page && !error && (
            <div className="space-y-3" aria-busy="true" aria-label="Loading">
              <Skeleton className="h-8 w-2/3" />
              <Skeleton className="h-24 w-full" />
            </div>
          )}
          {page && card && (
            <>
              {formError && !editing && (
                <Alert variant="destructive">
                  <AlertDescription>{formError}</AlertDescription>
                </Alert>
              )}
              {card.syncError && (
                <Alert variant="destructive">
                  <WarningCircle aria-hidden />
                  <AlertDescription>GitHub did not take the latest change: {card.syncError}. The board retries on the next sync.</AlertDescription>
                </Alert>
              )}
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

              {editing ? (
                <form onSubmit={(e) => void save(e)} className="grid gap-3">
                  <div className="grid gap-1.5">
                    <Label htmlFor="drawer-title">Title</Label>
                    <Input id="drawer-title" value={title} onChange={(e) => setTitle(e.target.value)} maxLength={256} autoComplete="off" />
                  </div>
                  <div className="grid gap-1.5">
                    <Label htmlFor="drawer-body">Description</Label>
                    <Textarea id="drawer-body" value={body} onChange={(e) => setBody(e.target.value)} rows={6} />
                  </div>
                  <div className="grid gap-1.5">
                    <Label htmlFor="drawer-labels">Labels</Label>
                    <LabelEditor id="drawer-labels" value={labels} onChange={setLabels} suggestions={knownLabels} disabled={saving} />
                  </div>
                  {repository && (
                    <div className="grid gap-1.5">
                      <Label htmlFor="drawer-pr">Pull request</Label>
                      <Input id="drawer-pr" value={prUrl} onChange={(e) => setPrUrl(e.target.value)} placeholder={`https://github.com/${repository}/pull/123`} autoComplete="off" />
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
                  {card.labels.length > 0 && (
                    <ul className="flex flex-wrap gap-1" aria-label="Labels">
                      {card.labels.map((l) => (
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
                      <span className="text-muted-foreground tabular-nums text-xs">
                        {p.points.toFixed(p.points % 1 === 0 ? 0 : 2)} / {p.max}
                      </span>
                    </li>
                  ))}
                </ul>
              </Block>

              <Block title="Conversation">
                {page.conversation ? (
                  <div className="space-y-1.5 rounded-lg border p-3 text-sm">
                    <div className="flex flex-wrap items-center gap-2">
                      <Link to={`/c/${page.conversation.id}`} className="font-medium underline-offset-2 hover:underline">
                        {page.conversation.title || "Open the conversation"}
                      </Link>
                      {page.conversation.running && <Badge variant="secondary">Working now</Badge>}
                    </div>
                    <p className="text-muted-foreground text-xs">
                      {page.conversation.tasksTotal > 0 ? `${page.conversation.tasksDone} of ${page.conversation.tasksTotal} tasks done` : "No tasks planned yet"}
                      {page.conversation.criteriaTotal > 0 ? ` · ${page.conversation.criteriaMet} of ${page.conversation.criteriaTotal} acceptance criteria met` : ""}
                    </p>
                  </div>
                ) : (
                  <p className="text-muted-foreground text-sm">{card.requestId ? "The linked conversation could not be read." : "No conversation yet. Move the card to Implement and the factory starts one."}</p>
                )}
              </Block>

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
                        <ul className={cn("divide-y")}>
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
                  <p className="text-muted-foreground text-sm">{card.prUrl ? "The pull request could not be read from GitHub." : "No pull request yet. It appears here when the factory opens one, or when you add its link."}</p>
                )}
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
        </div>
      </SheetPopup>
    </Sheet>
  )
}
