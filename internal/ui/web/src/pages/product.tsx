import {
  Archive,
  ArrowClockwise,
  ArrowRight,
  ArrowSquareOut,
  Bell,
  ChartBar,
  CheckCircle,
  Clock,
  Eye,
  EyeClosed,
  GearSix,
  GitBranch,
  GithubLogo,
  GitPullRequest,
  Hammer,
  Images,
  ListChecks,
  Pause,
  Plus,
  Rocket,
  SealCheck,
  TerminalWindow,
  Tray,
  UsersThree,
  WarningCircle,
  XCircle,
} from "@phosphor-icons/react"
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react"
import { Link, useNavigate, useParams } from "react-router"

import { api } from "@/api/client"
import type { GitHubIssueSummary, GitHubIssuesResponse, ProductPage } from "@/api/types"
import { formatModelName, harnessLabel } from "@/components/agent-tile"
import { AttachMarkdown } from "@/components/attach-markdown"
import { BarList, Gauge } from "@/components/charts"
import { CommandApprovals } from "@/components/command-approvals"
import { Confirm } from "@/components/confirm"
import { AttachImagesButton, DraftImageStrip, ImagePreviewDialog, type PreviewImage, useDraftImages } from "@/components/image-attachments"
import { IssuePicker, mergeDraftIssue, type SelectedIssue } from "@/components/issue-picker"
import { ProductShareDialog } from "@/components/product-share-dialog"
import { ContributorsTile, MilestonesTile, TeamRolesTile } from "@/components/team-metrics"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { Textarea } from "@/components/optics/textarea"
import { Loaded, PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { ScrollRegion } from "@/components/scroll-region"
import { BentoGrid, Chips, Meter, SearchInput, Tile } from "@/components/ui-kit"
import { withAttachment } from "@/lib/attach"
import { formatAgo, formatDuration, formatNumber, formatTime, formatUsd, matches } from "@/lib/format"
import { DEFAULT_MAX_ISSUES, parseGitHubIssueRefInRepo, resolveSources, revalidateIssueDraft } from "@/lib/github-issue"
import { fetchHome } from "@/lib/home"
import { safeGitHubRepoURL } from "@/lib/github-repo"
import { plainTitle } from "@/lib/text"
import { buildTurnFormData } from "@/lib/image-attach"
import { formatReasoning } from "@/lib/reasoning"
import { readCache, writeCache } from "@/lib/cache"
import { refreshProducts } from "@/lib/products"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"

const tips = {
  quality: "Share of problems caught before release, escaped defects, and advisory slop findings across this product.",
  delivery: "Released conversations, criteria shipped, and how elapsed wall time divides between active work and waiting.",
  release: "Product-level release gate, session sign-offs, production promotion, and recent releases for this product.",
  spend: "Model spend and token share across all conversations on this product.",
  requests: "Every conversation on this product that you can see, newest first, with progress and spend.",
  models: "Detailed breakdown of each harness, model, and reasoning effort used across conversations.",
  github: "Repository links and live open GitHub issues. Pick an issue to launch a new conversation for it.",
  inbox: "Items on this product waiting for your decision.",
  approvals: "Commands paused in Request Review mode on this product.",
}

function ProductReleaseCenter({
  product,
  d,
  onRefetch,
}: {
  product: string
  d: ProductPage
  onRefetch: () => void
}) {
  const [busy, setBusy] = useState(false)
  const rel = d.release
  const delivered = rel.delivered ?? []

  const runProductRelease = async (verb: "signoff" | "hold" | "merge", request: string, why?: string): Promise<boolean> => {
    setBusy(true)
    try {
      const body: Record<string, string> = { verb }
      if (request) body.request = request
      if (why) body.why = why
      await api.post(`/api/p/${encodeURIComponent(product)}/release`, body)
      toast.success(verb === "merge" ? `Released ${product}.` : verb === "signoff" ? "Signed off." : "Held back.")
      await Promise.all([fetchHome().catch(() => undefined), refreshProducts()])
      onRefetch()
      return true
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Product release action failed.")
      return false
    } finally {
      setBusy(false)
    }
  }

  return (
    <Tile
      id="product-release"
      info={tips.release}
      title="Product releases & gate"
      icon={<Rocket aria-hidden />}
      action={
        <div className="flex flex-wrap items-center gap-2">
          <Badge
            variant={
              rel.state === "green"
                ? "secondary"
                : rel.state === "red" || rel.state === "unavailable"
                  ? "destructive"
                  : "outline"
            }
          >
            {rel.state === "green"
              ? "Gate green"
              : rel.state === "red"
                ? "Gate red"
                : rel.state === "unavailable"
                  ? "Unavailable"
                  : "No staged release"}
          </Badge>
          {rel.tree && <span className="text-muted-foreground font-mono text-xs">{rel.tree.slice(0, 8)}</span>}
          {rel.canRelease && (
            <Confirm
              trigger={
                <Button size="sm" disabled={busy}>
                  <Rocket aria-hidden /> Release to everyone
                </Button>
              }
              title={`Release ${product} to everyone?`}
              description="This merges the staged product branch to production and marks all carried conversations as delivered."
              confirmLabel="Release to everyone"
              disabled={busy}
              onConfirm={() => runProductRelease("merge", rel.primaryRequest ?? "")}
            />
          )}
        </div>
      }
    >
      <div className="grid gap-4 lg:grid-cols-2">
        <div className="space-y-3">
          <p className="text-muted-foreground text-xs font-medium uppercase tracking-wide">Staged gate & conversations</p>
          {rel.requests.length === 0 ? (
            <p className="text-muted-foreground text-sm">
              {rel.reasons[0] || "No staged changes are waiting for release."}
            </p>
          ) : (
            <ul className="divide-y rounded-lg border">
              {rel.requests.map((req) => {
                const isPrimary = req.request === rel.primaryRequest
                const signedOff = req.standing.startsWith("signed off")
                const heldBack = req.standing === "held back"
                return (
                  <li key={req.request} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2.5 text-sm">
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-center gap-2">
                        <Link to={`/c/${req.request}/release`} className="font-mono text-xs font-medium hover:underline">
                          {req.request}
                        </Link>
                        <Badge variant={signedOff ? "secondary" : heldBack ? "destructive" : "outline"} className="text-xs">
                          {req.standing}
                        </Badge>
                      </div>
                      <Link to={`/c/${req.request}/release`} className="text-muted-foreground mt-0.5 inline-flex items-center gap-1 text-xs hover:underline">
                        <Images className="size-3" aria-hidden /> View session snapshots & review
                      </Link>
                    </div>
                    {isPrimary && (rel.canSignOff || rel.canHold) && (
                      <div className="flex items-center gap-1.5">
                        {rel.canSignOff && (
                          <Button size="xs" disabled={busy} onClick={() => void runProductRelease("signoff", req.request)}>
                            Sign off
                          </Button>
                        )}
                        {rel.canHold && (
                          <Confirm
                            trigger={
                              <Button variant="outline" size="xs" disabled={busy}>
                                <Pause aria-hidden /> Hold
                              </Button>
                            }
                            title="Hold back this release?"
                            description="Explain why staging should wait before releasing."
                            confirmLabel="Hold back"
                            field={{ label: "Why hold?" }}
                            disabled={busy}
                            onConfirm={(why) => runProductRelease("hold", req.request, why)}
                          />
                        )}
                      </div>
                    )}
                  </li>
                )
              })}
            </ul>
          )}

          {rel.reasons.length > 0 && rel.requests.length > 0 && (
            <ul className="text-muted-foreground list-disc space-y-0.5 pl-4 text-xs">
              {rel.reasons.map((r) => (
                <li key={r}>{r}</li>
              ))}
            </ul>
          )}

          {rel.checks.length > 0 && (
            <ul className="grid gap-1.5 sm:grid-cols-2">
              {rel.checks.map((c) => (
                <li key={c.name} className="flex items-center justify-between gap-2 rounded-md border px-2.5 py-1.5 text-xs">
                  <span className="font-medium">{c.name}</span>
                  <span className="inline-flex items-center gap-1">
                    {c.verdict.toLowerCase() === "pass" ? (
                      <CheckCircle className="size-3.5 text-emerald-600" weight="fill" aria-hidden />
                    ) : (
                      <XCircle className="text-danger size-3.5" weight="fill" aria-hidden />
                    )}
                    {c.verdict}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </div>

        <div className="space-y-3">
          <p className="text-muted-foreground text-xs font-medium uppercase tracking-wide">Release history</p>
          {delivered.length === 0 ? (
            <p className="text-muted-foreground text-sm">No production releases shipped for this product yet.</p>
          ) : (
            <ul className="divide-y rounded-lg border">
              {delivered.slice(0, 6).map((row) => (
                <li key={`${row.request}-${row.at}`} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs">
                  <div className="min-w-0">
                    <Link to={`/c/${row.request}/release`} className="block truncate font-medium hover:underline">
                      {row.title}
                    </Link>
                    <span className="text-muted-foreground">
                      <span className="font-mono">{row.request}</span>
                      {row.by ? ` · by ${row.by}` : ""}
                      {row.at > 0 ? ` · ${formatTime(row.at)}` : ""}
                    </span>
                  </div>
                  {row.promotion && <Badge variant="secondary">{row.promotion}</Badge>}
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </Tile>
  )
}

function ProductComposer({
  product,
  repoSlug,
  initialIssues,
  onCancel,
}: {
  product: string
  repoSlug?: string
  initialIssues?: SelectedIssue[]
  onCancel: () => void
}) {
  const navigate = useNavigate()
  const [text, setText] = useState("")
  const [issues, setIssues] = useState<SelectedIssue[]>(initialIssues ?? [])
  const [issueDraft, setIssueDraft] = useState("")
  const [repoCap, setRepoCap] = useState<number>(DEFAULT_MAX_ISSUES)
  const [issueError, setIssueError] = useState<string | null>(null)
  const [submitError, setSubmitError] = useState<string | null>(null)
  const [sending, setSending] = useState(false)
  const [preview, setPreview] = useState<PreviewImage | null>(null)
  const inFlight = useRef(false)
  const draft = useDraftImages(sending)

  const trimmedText = text.trim()
  const trimmedDraft = issueDraft.trim()
  const hasIssues = issues.length > 0 || Boolean(trimmedDraft)
  const canSubmit = Boolean(trimmedText || hasIssues || draft.images.length > 0)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (inFlight.current || sending || !canSubmit) return
    setSubmitError(null)

    let issueField: string | string[] | undefined
    if (trimmedDraft && issues.length === 0) {
      const parsed = parseGitHubIssueRefInRepo(trimmedDraft, repoSlug)
      if (parsed.error !== null) {
        setIssueError(parsed.error)
        return
      }
      issueField = trimmedDraft
    } else if (hasIssues) {
      if (repoSlug) {
        for (const item of issues) {
          const checked = parseGitHubIssueRefInRepo(item.ref, repoSlug)
          if (checked.error !== null) {
            setIssueError(checked.error)
            return
          }
        }
      }
      const merged = mergeDraftIssue(issues, trimmedDraft, repoSlug, repoCap)
      if (merged.error !== null) {
        setIssueError(merged.error)
        return
      }
      const [first] = merged.issues
      issueField = merged.issues.length === 1 && first ? first.ref : merged.issues.map((i) => i.ref)
    }

    inFlight.current = true
    setSending(true)
    try {
      const fields: Record<string, string | string[]> = { text: trimmedText, product }
      if (issueField !== undefined) fields.issue = issueField
      const payload = buildTurnFormData(fields, draft.images)
      const { id } = await api.post<{ id: string }>("/api/conversations", payload)
      draft.clearImages()
      toast.success("Your conversation is started.")
      navigate(`/c/${id}`)
    } catch (err) {
      const msg = err instanceof Error ? err.message : "The conversation did not start."
      setSubmitError(msg)
      toast.error(msg)
      setSending(false)
    } finally {
      inFlight.current = false
    }
  }

  return (
    <Tile
      id="product-start"
      info={`Start a new conversation targeting ${product}.`}
      title={`Start a conversation on ${product}`}
      action={
        <Button type="button" variant="ghost" size="sm" disabled={sending} onClick={onCancel}>
          Close
        </Button>
      }
    >
      <form
        onSubmit={(e) => void submit(e)}
        {...draft.dropProps}
        className={cn("grid gap-3 rounded-lg transition-shadow", draft.dragging && "ring-ring ring-2 ring-offset-2")}
      >
        <IssuePicker
          repo={repoSlug}
          issues={issues}
          onChange={(next) => {
            setIssues(next)
            setIssueError(null)
            setSubmitError(null)
          }}
          onCapChange={(_slug, nextCap) => setRepoCap(nextCap)}
          draftValue={issueDraft}
          onDraftChange={(next) => {
            setIssueDraft(next)
            setSubmitError(null)
            setIssueError((cur) => revalidateIssueDraft(next, cur, repoSlug))
          }}
          maxIssues={repoCap}
          inputId="product-conversation-issue"
          label="GitHub issue (optional)"
          externalError={issueError}
          disabled={sending}
        />
        <Label htmlFor="product-conversation-text" className="sr-only">
          What do you want to change on {product}?
        </Label>
        <Textarea
          id="product-conversation-text"
          value={text}
          disabled={sending}
          onChange={(e) => {
            setText(e.target.value)
            setSubmitError(null)
          }}
          onPaste={draft.onPaste}
          rows={3}
          required={!hasIssues && draft.images.length === 0}
          className="max-h-80"
          placeholder={
            hasIssues
              ? "Optional extra notes or constraints for the issue, or attach images"
              : `Describe what to build or change on ${product}, or attach images`
          }
        />
        <DraftImageStrip images={draft.images} disabled={sending} onRemove={draft.removeImage} onPreview={setPreview} />
        {submitError && (
          <Alert variant="destructive">
            <WarningCircle aria-hidden />
            <AlertDescription>{submitError}</AlertDescription>
          </Alert>
        )}
        <div className="flex flex-wrap items-center justify-end gap-2">
          <AttachImagesButton disabled={sending} count={draft.images.length} onFiles={draft.addFiles} />
          <AttachMarkdown disabled={sending} onText={(attached) => setText((t) => withAttachment(t, attached))} />
          <Button type="submit" disabled={sending || !canSubmit}>
            <Plus aria-hidden /> {sending ? "Starting…" : "Start conversation"}
          </Button>
        </div>
      </form>
      <ImagePreviewDialog image={preview} onClose={() => setPreview(null)} />
    </Tile>
  )
}

function StatusRibbon({ d }: { d: ProductPage }) {
  const activeConversations = d.active?.conversations ?? d.requests.filter((r) => !r.state.startsWith("done")).length
  const activeBuilding = d.active?.building ?? d.requests.filter((r) => r.building).length
  const needsYouCount = d.active?.needsYou ?? d.inbox?.length ?? 0
  const approvalsCount = d.active?.approvals ?? d.approvals?.length ?? 0
  const release = d.release ?? { state: "idle" as const, green: false, reasons: [], requests: [], checks: [] }
  const obs = d.observer
  const obsActive = Boolean(obs && (obs.watching ?? obs.on))
  const obsConvs = obs?.conversations ?? []
  const preview = d.preview

  return (
    <div className="bg-card grid grid-cols-1 divide-y rounded-xl border shadow-xs sm:grid-cols-2 sm:divide-y-0 lg:grid-cols-4 lg:divide-x">
      <div className="flex flex-col gap-1 p-3.5">
        <div className="text-muted-foreground flex items-center justify-between text-xs font-medium">
          <span>Active work</span>
          <Hammer className="size-4" aria-hidden />
        </div>
        <p className="text-lg font-semibold tabular-nums">{formatNumber(activeConversations)} active</p>
        <p className="text-muted-foreground text-xs tabular-nums">
          {formatNumber(activeBuilding)} building · {formatNumber(needsYouCount)} waiting · {formatNumber(approvalsCount)} {approvalsCount === 1 ? "approval" : "approvals"}
        </p>
      </div>

      <div className="flex flex-col gap-1 p-3.5 sm:border-l lg:border-l-0">
        <div className="text-muted-foreground flex items-center justify-between text-xs font-medium">
          <span>Preview</span>
          <ArrowSquareOut className="size-4" aria-hidden />
        </div>
        {preview?.running ? (
          <>
            <p className="text-sm font-semibold">Running locally</p>
            <a
              href={preview.url}
              target="_blank"
              rel="noopener noreferrer"
              className="text-primary truncate font-mono text-xs underline underline-offset-2"
            >
              {preview.url}
            </a>
          </>
        ) : preview?.other ? (
          <>
            <p className="text-sm font-semibold">Busy on another product</p>
            <p className="text-muted-foreground truncate text-xs">Serving {preview.other}</p>
          </>
        ) : preview?.failed ? (
          <>
            <p className="text-danger text-sm font-semibold">Preview failed</p>
            <p className="text-muted-foreground line-clamp-2 text-xs">{preview.failed}</p>
          </>
        ) : (
          <>
            <p className="text-sm font-semibold">Idle</p>
            <p className="text-muted-foreground text-xs">Start a preview from any built conversation.</p>
          </>
        )}
      </div>

      <div className="flex flex-col gap-1 border-t p-3.5 lg:border-t-0">
        <div className="text-muted-foreground flex items-center justify-between text-xs font-medium">
          <span>Release gate</span>
          <Rocket className="size-4" aria-hidden />
        </div>
        <div className="flex items-center gap-2">
          <Badge
            variant={
              release.state === "green"
                ? "secondary"
                : release.state === "red" || release.state === "unavailable"
                  ? "destructive"
                  : "outline"
            }
          >
            {release.state === "green"
              ? "Ready to release"
              : release.state === "red"
                ? "Blocked"
                : release.state === "unavailable"
                  ? "Unavailable"
                  : "Idle"}
          </Badge>
          {release.tree && <span className="text-muted-foreground truncate font-mono text-[0.6875rem]">{release.tree.slice(0, 8)}</span>}
        </div>
        <p className="text-muted-foreground line-clamp-2 text-xs">
          {release.reasons.length > 0
            ? release.reasons[0]
            : release.state === "green"
              ? `${formatNumber(release.checks.length)} check(s) passing on staging.`
              : "Nothing staged for release yet."}
        </p>
      </div>

      <div className="flex flex-col gap-1 border-t p-3.5 sm:border-l lg:border-t-0 lg:border-l-0">
        <div className="text-muted-foreground flex items-center justify-between text-xs font-medium">
          <span>Observer</span>
          {obsActive ? <Eye className="size-4" aria-hidden /> : <EyeClosed className="size-4" aria-hidden />}
        </div>
        <p className="text-sm font-semibold capitalize">{obsActive ? (obs?.status && obs.status !== "off" ? obs.status : "watching") : "Not observing"}</p>
        {obs?.current ? (
          <p className="text-muted-foreground truncate text-xs">
            Acting on{" "}
            <Link to={`/c/${obs.current.request}`} className="text-foreground font-mono underline underline-offset-2">
              {obs.current.request}
            </Link>
          </p>
        ) : obsActive && !obs?.watchingProduct && obsConvs.length > 0 ? (
          <p className="text-muted-foreground text-xs tabular-nums">
            Watching {formatNumber(obsConvs.length)} conversation{obsConvs.length === 1 ? "" : "s"} on this product.
          </p>
        ) : (
          <p className="text-muted-foreground text-xs tabular-nums">
            {formatNumber(obs?.recent.length ?? 0)} recent decision(s) on this product.
          </p>
        )}
      </div>
    </div>
  )
}

function GitHubIssuesTile({
  repoSlug,
  repoUrl,
  canStart,
  onWorkOnIssue,
}: {
  repoSlug: string
  repoUrl?: string
  canStart: boolean
  onWorkOnIssue: (issue: GitHubIssueSummary) => void
}) {
  const cacheKey = `/api/github/issues?${new URLSearchParams({ repo: repoSlug, state: "open" }).toString()}`
  const [cached, setCached] = useState<GitHubIssuesResponse | null>(() => readCache<GitHubIssuesResponse>(cacheKey))
  const [loading, setLoading] = useState(false)

  const refreshIssues = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.get<GitHubIssuesResponse>(cacheKey)
      if (res && typeof res.authenticated === "boolean") {
        writeCache(cacheKey, res)
        setCached(res)
      }
    } catch {
      return
    } finally {
      setLoading(false)
    }
  }, [cacheKey])

  useEffect(() => {
    const ctl = new AbortController()
    api
      .get<GitHubIssuesResponse>(cacheKey, ctl.signal)
      .then((res) => {
        if (ctl.signal.aborted) return
        if (res && typeof res.authenticated === "boolean") {
          writeCache(cacheKey, res)
          setCached(res)
        }
      })
      .catch(() => undefined)
    return () => ctl.abort()
  }, [cacheKey])

  const openIssues = cached?.authenticated ? (cached.issues ?? []) : []

  return (
    <Tile
      id="github-issues"
      info={tips.github}
      title="GitHub repository & issues"
      icon={<GithubLogo aria-hidden />}
      action={
        <div className="flex flex-wrap items-center gap-2">
          {repoUrl && (
            <>
              <Button render={<a href={`${repoUrl}/issues`} target="_blank" rel="noopener noreferrer" />} nativeButton={false} variant="outline" size="xs">
                <ListChecks aria-hidden /> Issues
              </Button>
              <Button render={<a href={`${repoUrl}/pulls`} target="_blank" rel="noopener noreferrer" />} nativeButton={false} variant="outline" size="xs">
                <GitPullRequest aria-hidden /> PRs
              </Button>
            </>
          )}
          <Button type="button" variant="outline" size="xs" disabled={loading} onClick={() => void refreshIssues()}>
            <ArrowClockwise className={cn(loading && "animate-spin")} aria-hidden /> Refresh
          </Button>
        </div>
      }
    >
      {openIssues.length === 0 ? (
        <p className="text-muted-foreground text-xs">
          {cached && !cached.authenticated
            ? cached.error || "Sign in to GitHub in Connections to browse live open issues."
            : "No open GitHub issues cached yet. Use Issues on GitHub or click Refresh."}
        </p>
      ) : (
        <ul className="divide-y rounded-lg border">
          {openIssues.slice(0, 8).map((iss) => (
            <li key={iss.ref} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs">
              <div className="flex min-w-0 items-center gap-2">
                <span className="text-muted-foreground shrink-0 font-mono">#{iss.number}</span>
                <a href={iss.url} target="_blank" rel="noopener noreferrer" className="truncate font-medium hover:underline">
                  {iss.title}
                </a>
                {iss.labels?.slice(0, 2).map((lb) => (
                  <Badge key={lb} variant="outline" className="text-[0.625rem]">
                    {lb}
                  </Badge>
                ))}
              </div>
              {canStart && (
                <Button type="button" variant="secondary" size="xs" onClick={() => onWorkOnIssue(iss)}>
                  Work on issue
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
    </Tile>
  )
}

type Filter = "all" | "active" | "needs" | "done"

export function ProductPageView() {
  const { product = "" } = useParams()
  const page = usePage<ProductPage>(`/api/p/${encodeURIComponent(product)}`, 5000)
  const [composeOpen, setComposeOpen] = useState(false)
  const [composeIssues, setComposeIssues] = useState<SelectedIssue[]>([])
  const [shareOpenFor, setShareOpenFor] = useState<string | null>(null)
  const [q, setQ] = useState("")
  const [filter, setFilter] = useState<Filter>("all")

  const rows = useMemo(() => {
    const reqs = page.data?.requests ?? []
    return reqs.filter((r) => {
      const done = r.state.startsWith("done")
      const matchFilter =
        filter === "all" ||
        (filter === "active" ? !done : filter === "needs" ? Boolean(r.needsYou) : done)
      const rowSources = resolveSources(r.sources, r.source)
      return matchFilter && matches(q, r.title, r.id, r.now ?? "", r.state, ...rowSources.map((s) => s.ref))
    })
  }, [page.data?.requests, q, filter])

  return (
    <PageBody>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          const repo = d.repository
          const repoUrl = repo?.slug ? safeGitHubRepoURL({ slug: repo.slug, url: repo.url }) : undefined
          const inbox = d.inbox ?? []
          const pendingApprovals = d.approvals ?? []
          const activeTotal = d.requests.filter((r) => !r.state.startsWith("done")).length
          const needsCount = d.requests.filter((r) => r.needsYou).length
          const doneCount = d.requests.length - activeTotal

          return (
            <div className="space-y-4">
              <PageHeader
                title={
                  <span className="flex flex-wrap items-center gap-2">
                    <span className="font-mono">{product}</span>
                    {d.team && (
                      <Badge variant="outline" render={<Link to={`/t/${encodeURIComponent(d.team.slug)}`} />} className="text-xs font-normal hover:bg-muted">
                        Team: {d.team.name}
                      </Badge>
                    )}
                  </span>
                }
                description={
                  d.requests.length > 0
                    ? `First conversation opened ${formatTime(d.started)}, last activity ${formatAgo(d.updated)}.`
                    : "Monitor repository health, conversations, active builds, and release readiness for this product."
                }
                actions={
                  <>
                    {d.canStart && !d.archived && (
                      <Button type="button" size="sm" onClick={() => setComposeOpen((o) => !o)}>
                        <Plus aria-hidden /> {composeOpen ? "Hide composer" : "New conversation"}
                      </Button>
                    )}
                    <Button type="button" variant="outline" size="sm" onClick={() => setShareOpenFor(product)}>
                      <UsersThree aria-hidden />
                      {d.canManageAccess ? (
                        (d.memberCount ?? 0) > 0 ? `Share (${d.memberCount})` : "Share"
                      ) : (
                        "Access"
                      )}
                    </Button>
                    <Button render={<Link to={`/p/${encodeURIComponent(product)}/settings`} />} variant="outline" size="sm">
                      <GearSix aria-hidden /> Settings
                    </Button>
                  </>
                }
              />

              {d.archived && (
                <Alert>
                  <Archive aria-hidden />
                  <AlertTitle>This project is archived</AlertTitle>
                  <AlertDescription className="flex flex-wrap items-center justify-between gap-3">
                    <span>Archived projects are hidden from the active sidebar and cannot start new conversations.</span>
                    {d.level === "operator" && (
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        onClick={async () => {
                          try {
                            const res = await api.post<{ notice: string }>(`/api/p/${encodeURIComponent(product)}/archive`, { archived: "0" })
                            toast.success(res.notice)
                            await Promise.all([fetchHome().catch(() => undefined), refreshProducts()])
                            page.refetch()
                          } catch (err) {
                            toast.error(err instanceof Error ? err.message : "Could not restore project.")
                          }
                        }}
                      >
                        <Archive aria-hidden /> Restore project
                      </Button>
                    )}
                  </AlertDescription>
                </Alert>
              )}

              <ProductShareDialog
                key={product}
                product={product}
                open={shareOpenFor === product}
                onOpenChange={(next) => setShareOpenFor(next ? product : null)}
                onChanged={() => page.refetch()}
              />

              {repo && (
                <div className="flex flex-wrap items-center gap-2 text-xs">
                  {repo.slug && (
                    repoUrl ? (
                      <Badge variant="outline" className="gap-1.5 font-mono" render={<a href={repoUrl} target="_blank" rel="noopener noreferrer" />}>
                        <GithubLogo className="size-3.5" aria-hidden />
                        {repo.slug}
                      </Badge>
                    ) : (
                      <Badge variant="outline" className="gap-1.5 font-mono">
                        <GithubLogo className="size-3.5" aria-hidden />
                        {repo.slug}
                      </Badge>
                    )
                  )}
                  {repo.defaultBranch && (
                    <Badge variant="outline" className="gap-1 font-mono">
                      <GitBranch className="size-3" aria-hidden />
                      {repo.defaultBranch}
                    </Badge>
                  )}
                  {repo.stagingBranch && (
                    <Badge variant="outline" className="gap-1 font-mono">
                      <GitBranch className="size-3" aria-hidden />
                      staging: {repo.stagingBranch}
                    </Badge>
                  )}
                  {(repo.stack || repo.productType) && (
                    <Badge variant="secondary">{repo.stack || repo.productType}</Badge>
                  )}
                  <Badge variant={repo.healthy ? "secondary" : "destructive"}>
                    {repo.healthy ? "Repository ready" : "Repository issue"}
                  </Badge>
                </div>
              )}

              {repo && !repo.healthy && (
                <Alert variant="destructive">
                  <WarningCircle aria-hidden />
                  <AlertTitle>Repository unavailable</AlertTitle>
                  <AlertDescription>
                    {repo.diagnostic || "The local Git repository for this product is missing or has unreadable configuration."}{" "}
                    Historical conversation records remain readable below.
                  </AlertDescription>
                </Alert>
              )}

              {composeOpen && d.canStart && !d.archived && (
                <ProductComposer
                  key={composeIssues.map((i) => i.ref).join(",")}
                  product={product}
                  repoSlug={repo?.slug}
                  initialIssues={composeIssues}
                  onCancel={() => {
                    setComposeOpen(false)
                    setComposeIssues([])
                  }}
                />
              )}

              <StatusRibbon d={d} />

              <ProductReleaseCenter product={product} d={d} onRefetch={() => page.refetch()} />

              {(d.milestones?.length ?? 0) > 0 && <MilestonesTile milestones={d.milestones ?? []} />}

              {(inbox.length > 0 || pendingApprovals.length > 0) && (
                <div className={cn("grid gap-4", inbox.length > 0 && pendingApprovals.length > 0 && "lg:grid-cols-2")}>
                  {inbox.length > 0 && (
                    <Tile id="product-inbox" info={tips.inbox} title="Needs you" icon={<Bell aria-hidden />} className="border-amber-500/40">
                      <ul className="divide-y">
                        {inbox.map((item) => (
                          <li key={`${item.request}-${item.what}`} className="relative flex items-center gap-3 py-2.5 first:pt-0 last:pb-0">
                            <span className="grid size-8 shrink-0 place-items-center rounded-full bg-amber-500/15 text-amber-700 dark:text-amber-300">
                              <Bell className="size-4" weight="fill" aria-hidden />
                            </span>
                            <div className="min-w-0 flex-1">
                              <Link to={`/c/${item.request}/release`} className="text-sm font-medium outline-none after:absolute after:inset-0 focus-visible:underline">
                                {item.what}
                              </Link>
                              <p className="text-muted-foreground truncate text-xs">{plainTitle(item.title)}</p>
                            </div>
                            <ArrowRight className="text-muted-foreground size-4 shrink-0" aria-hidden />
                          </li>
                        ))}
                      </ul>
                    </Tile>
                  )}
                  {pendingApprovals.length > 0 && (
                    <Tile id="product-approvals" info={tips.approvals} title="Command approvals" icon={<TerminalWindow aria-hidden />}>
                      <CommandApprovals items={pendingApprovals} showRequest />
                    </Tile>
                  )}
                </div>
              )}

              <Tile
                id="requests"
                info={tips.requests}
                title="Conversations"
                icon={<Tray aria-hidden />}
                action={
                  <span className="text-muted-foreground text-xs tabular-nums" aria-live="polite">
                    {formatNumber(rows.length)} of {formatNumber(d.requests.length)}
                  </span>
                }
              >
                {d.requests.length === 0 ? (
                  <Empty>
                    <EmptyHeader>
                      <EmptyMedia variant="icon">
                        <Tray />
                      </EmptyMedia>
                      <EmptyTitle>No conversations yet</EmptyTitle>
                      <EmptyDescription>
                        {d.canStart
                          ? "Start your first conversation on this repository to plan and build the next change."
                          : "No conversations on this product that you can see yet."}
                      </EmptyDescription>
                    </EmptyHeader>
                    {d.canStart && (
                      <EmptyContent>
                        <Button type="button" onClick={() => setComposeOpen(true)}>
                          <Plus aria-hidden /> Start first conversation
                        </Button>
                      </EmptyContent>
                    )}
                  </Empty>
                ) : (
                  <>
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <SearchInput value={q} onChange={setQ} label="Search product conversations" placeholder="Search conversations" className="w-full sm:w-80" />
                      <Chips
                        label="Conversation state"
                        value={filter}
                        onChange={(v) => setFilter(v as Filter)}
                        options={[
                          { value: "all", label: "All", count: d.requests.length },
                          ...(activeTotal > 0 ? [{ value: "active", label: "Active", count: activeTotal }] : []),
                          ...(needsCount > 0 ? [{ value: "needs", label: "Needs you", count: needsCount }] : []),
                          ...(doneCount > 0 ? [{ value: "done", label: "Done", count: doneCount }] : []),
                        ]}
                      />
                    </div>
                    {rows.length === 0 ? (
                      <p className="text-muted-foreground py-6 text-center text-sm">No conversation matches.</p>
                    ) : (
                      <ScrollRegion label="Conversations" className="max-h-[34rem] overflow-y-auto rounded-lg border">
                        <table className="w-full text-sm tabular-nums">
                          <thead>
                            <tr className="bg-muted/50 text-muted-foreground sticky top-0 z-10 text-left text-xs backdrop-blur">
                              <th scope="col" className="px-3.5 py-2.5 font-medium">Conversation</th>
                              <th scope="col" className="px-3 py-2.5 font-medium">State</th>
                              <th scope="col" className="w-36 px-3 py-2.5 font-medium">Progress</th>
                              <th scope="col" className="px-3 py-2.5 text-right font-medium">Criteria</th>
                              <th scope="col" className="px-3 py-2.5 text-right font-medium">Slop</th>
                              <th scope="col" className="px-3 py-2.5 text-right font-medium">Working</th>
                              <th scope="col" className="px-3 py-2.5 text-right font-medium">Tokens</th>
                              <th scope="col" className="px-3.5 py-2.5 text-right font-medium">Cost</th>
                            </tr>
                          </thead>
                          <tbody className="divide-y">
                            {rows.map((r) => {
                              const rowSources = resolveSources(r.sources, r.source)
                              return (
                                <tr key={r.id} className="hover:bg-muted/40 transition-colors">
                                  <td className="max-w-lg px-3.5 py-3">
                                    <Link to={`/c/${r.id}`} className="line-clamp-2 font-medium outline-none hover:underline focus-visible:underline">
                                      {r.title}
                                    </Link>
                                    {r.now && <span className="text-muted-foreground mt-0.5 block line-clamp-1 text-xs">{r.now}</span>}
                                    <div className="text-muted-foreground mt-1 flex flex-wrap items-center gap-1.5 text-xs">
                                      <span className="font-mono">{r.id}</span>
                                      {r.opener && <span>by {r.opener}</span>}
                                      {(r.snapshotCount ?? 0) > 0 && (
                                        <Badge variant="outline" className="gap-1 text-[0.625rem]">
                                          <Images className="size-3" aria-hidden />
                                          {formatNumber(r.snapshotCount ?? 0)} snapshot{r.snapshotCount === 1 ? "" : "s"}
                                        </Badge>
                                      )}
                                      {rowSources.slice(0, 2).map((src) => (
                                        <Badge key={src.ref} variant="outline" className="font-mono text-[0.625rem]">
                                          {src.ref}
                                        </Badge>
                                      ))}
                                      {r.building && <Badge variant="secondary" className="text-[0.625rem]">Building</Badge>}
                                      {r.needsYou && <Badge variant="secondary" className="text-[0.625rem]">Needs you</Badge>}
                                    </div>
                                  </td>
                                  <td className="px-3 py-3">
                                    <Badge variant="secondary">{r.state}</Badge>
                                  </td>
                                  <td className="px-3 py-3">
                                    <div className="space-y-1">
                                      <Meter value={r.lanesDone} max={r.lanes} tone="bg-emerald-500" />
                                      <p className="text-muted-foreground text-xs">{r.lanesDone} of {r.lanes} parts</p>
                                    </div>
                                  </td>
                                  <td className="px-3 py-3 text-right">{r.criteriaMet ?? r.lanesDone} of {r.criteriaTotal ?? r.lanes}</td>
                                  <td className="px-3 py-3 text-right">{(r.advisorySlop ?? 0) === 0 ? "0 findings" : formatNumber(r.advisorySlop ?? 0)}</td>
                                  <td className="px-3 py-3 text-right">{formatDuration(r.seconds)}</td>
                                  <td className="px-3 py-3 text-right">{formatNumber(r.tokens)}</td>
                                  <td className="px-3.5 py-3 text-right">{r.usd > 0 || r.tokens === 0 ? formatUsd(r.usd) : "n/a"}</td>
                                </tr>
                              )
                            })}
                          </tbody>
                        </table>
                      </ScrollRegion>
                    )}
                  </>
                )}
              </Tile>

              <BentoGrid>
                <Tile id="product-quality" info={tips.quality} title="Quality & catch rate" icon={<SealCheck aria-hidden />} className="md:col-span-3 xl:col-span-4">
                  <Gauge value={d.catchRate ?? null} label="catch rate" />
                  <div className="grid grid-cols-3 divide-x rounded-lg border py-2.5 text-center text-xs tabular-nums">
                    <div className="px-2">
                      <p className="text-muted-foreground">Found</p>
                      <p className="mt-0.5 text-base font-semibold">{formatNumber(d.found ?? 0)}</p>
                    </div>
                    <div className="px-2">
                      <p className="text-muted-foreground">Escaped</p>
                      <p className="mt-0.5 text-base font-semibold">{formatNumber(d.escaped ?? 0)}</p>
                    </div>
                    <div className="px-2">
                      <p className="text-muted-foreground">Advisory slop</p>
                      <p className="mt-0.5 text-base font-semibold">{(d.advisorySlop ?? 0) === 0 ? "0 findings" : formatNumber(d.advisorySlop ?? 0)}</p>
                    </div>
                  </div>
                  <p className="text-muted-foreground text-center text-xs tabular-nums">
                    {formatNumber(d.questions ?? 0)} follow-up question{d.questions === 1 ? "" : "s"} asked after plan confirmation.
                  </p>
                </Tile>

                <Tile id="product-delivery" info={tips.delivery} title="Delivery & time split" icon={<Clock aria-hidden />} className="md:col-span-3 xl:col-span-4">
                  <div className="space-y-3">
                    <div className="space-y-1.5">
                      <div className="flex items-baseline justify-between text-xs">
                        <span className="text-muted-foreground">Released</span>
                        <span className="font-medium tabular-nums">{formatNumber(d.released ?? 0)} of {formatNumber(d.requests.length)}</span>
                      </div>
                      <Meter value={d.released ?? 0} max={Math.max(1, d.requests.length)} tone="bg-emerald-500" />
                    </div>
                    <div className="space-y-1.5">
                      <div className="flex items-baseline justify-between text-xs">
                        <span className="text-muted-foreground">Criteria shipped</span>
                        <span className="font-medium tabular-nums">{formatNumber(d.criteriaMet ?? 0)} of {formatNumber(d.criteriaTotal ?? 0)}</span>
                      </div>
                      <Meter value={d.criteriaMet ?? 0} max={Math.max(1, d.criteriaTotal ?? 0)} tone="bg-blue-500" />
                    </div>
                    <div className="space-y-2 border-t pt-3">
                      <div className="flex items-baseline justify-between text-xs">
                        <span className="text-muted-foreground">Elapsed wall time</span>
                        <span className="font-semibold tabular-nums">{formatDuration(d.elapsed)}</span>
                      </div>
                      {(() => {
                        const totalTime = Math.max(1, d.spend.seconds + d.waiting)
                        const workPct = Math.round((d.spend.seconds / totalTime) * 100)
                        const waitPct = 100 - workPct
                        return (
                          <>
                            <div className="bg-muted flex h-2.5 w-full overflow-hidden rounded-full" role="img" aria-label={`Working ${workPct}%, Waiting ${waitPct}%`}>
                              <div className="bg-blue-500 h-full" style={{ width: `${workPct}%` }} />
                              <div className="bg-zinc-400/60 h-full" style={{ width: `${waitPct}%` }} />
                            </div>
                            <div className="text-muted-foreground flex items-center justify-between text-xs tabular-nums">
                              <span className="inline-flex items-center gap-1.5">
                                <span className="size-2 rounded-full bg-blue-500" aria-hidden />
                                Working: {formatDuration(d.spend.seconds)}
                              </span>
                              <span className="inline-flex items-center gap-1.5">
                                <span className="size-2 rounded-full bg-zinc-400/60" aria-hidden />
                                Waiting: {formatDuration(d.waiting)}
                              </span>
                            </div>
                          </>
                        )
                      })()}
                    </div>
                  </div>
                </Tile>

                <Tile id="product-spend" info={tips.spend} title="Spend & model share" icon={<ChartBar aria-hidden />} className="md:col-span-6 xl:col-span-4">
                  <div className="grid grid-cols-2 gap-3 rounded-lg border p-3 tabular-nums">
                    <div>
                      <p className="text-muted-foreground text-xs">Cost</p>
                      <p className="mt-0.5 text-xl font-semibold">
                        {d.spend.usd > 0 || d.spend.tokens === 0 ? formatUsd(d.spend.usd) : "n/a"}
                      </p>
                    </div>
                    <div>
                      <p className="text-muted-foreground text-xs">Tokens</p>
                      <p className="mt-0.5 text-xl font-semibold">{formatNumber(d.spend.tokens)}</p>
                    </div>
                  </div>
                  <BarList
                    rows={d.models
                      .slice()
                      .sort((a, b) => b.tokens - a.tokens)
                      .slice(0, 5)
                      .map((m) => ({
                        label: [harnessLabel(m.harness), m.model ? formatModelName(m.model) : "Default", m.thinking ? formatReasoning(m.thinking) : ""].filter(Boolean).join(" · "),
                        value: m.tokens,
                        tone: "bg-violet-500",
                      }))}
                    empty="No model usage yet."
                  />
                </Tile>
              </BentoGrid>

              <BentoGrid>
                <ContributorsTile contributors={d.contributors ?? []} className="md:col-span-6 xl:col-span-12" />
                <TeamRolesTile roles={d.teamRoles ?? []} className="md:col-span-6 xl:col-span-12" />
              </BentoGrid>

              {repo?.slug && (
                <GitHubIssuesTile
                  repoSlug={repo.slug}
                  repoUrl={repoUrl ?? undefined}
                  canStart={d.canStart && !d.archived}
                  onWorkOnIssue={(iss) => {
                    setComposeIssues([{ ref: iss.ref, url: iss.url, title: iss.title, state: iss.state, author: iss.author }])
                    setComposeOpen(true)
                  }}
                />
              )}

              {d.unreadable > 0 && (
                <p className="text-muted-foreground text-sm">
                  {formatNumber(d.unreadable)} {d.unreadable === 1 ? "conversation" : "conversations"} could not be read and {d.unreadable === 1 ? "is" : "are"} not counted.
                </p>
              )}

              {d.models.length > 0 && (
                <Tile id="models" info={tips.models} title="Models">
                  <ScrollRegion label="Models" className="rounded-lg border">
                    <table className="w-full text-sm tabular-nums">
                      <thead>
                        <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
                          <th scope="col" className="px-3 py-2 font-medium">Model</th>
                          <th scope="col" className="px-3 py-2 text-right font-medium">Runs</th>
                          <th scope="col" className="px-3 py-2 text-right font-medium">Tokens</th>
                          <th scope="col" className="px-3 py-2 text-right font-medium">Cost</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y">
                        {d.models.map((m) => (
                          <tr key={`${m.harness}/${m.model}/${m.thinking}`}>
                            <td className="px-3 py-2 text-xs font-medium">
                              {[harnessLabel(m.harness), m.model ? formatModelName(m.model) : "", m.thinking ? formatReasoning(m.thinking) : ""].filter(Boolean).join(" · ") || "Unknown"}
                            </td>
                            <td className="px-3 py-2 text-right">{formatNumber(m.runs)}</td>
                            <td className="px-3 py-2 text-right">{formatNumber(m.tokens)}</td>
                            <td className="px-3 py-2 text-right">{m.usd > 0 || m.tokens === 0 ? formatUsd(m.usd) : "n/a"}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </ScrollRegion>
                </Tile>
              )}
            </div>
          )
        }}
      </Loaded>
    </PageBody>
  )
}
