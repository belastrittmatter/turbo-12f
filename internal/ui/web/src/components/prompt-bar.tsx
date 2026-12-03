import {
  ArrowUp,
  FileText,
  Folder,
  GithubLogo,
  Image as ImageIcon,
  Plus,
  SpinnerGap,
  WarningCircle,
  X,
} from "@phosphor-icons/react"
import { ConnectGate, useCan } from "@/components/connect-gate"
import { useRef, useState, type FormEvent, type ReactNode } from "react"
import { useNavigate } from "react-router"

import { api } from "@/api/client"
import { AgentPicker, harnessLabel, isHarnessConnected, isValidAgent, validateModelName, type Agent, type AgentSelection } from "@/components/agent-tile"
import { DraftImageStrip, ImagePreviewDialog, type PreviewImage, useDraftImages } from "@/components/image-attachments"
import { IssuePicker, mergeDraftIssue, type SelectedIssue } from "@/components/issue-picker"
import { ModeSwitch } from "@/components/mode-switch"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/optics/dropdown-menu"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { Textarea } from "@/components/optics/textarea"
import { Tooltip, TooltipContent, TooltipTrigger, Tip } from "@/components/optics/tooltip"
import { RepoPicker, type RepoTarget } from "@/components/repo-picker"
import { attachAccept, readAttachment, withAttachment } from "@/lib/attach"
import { buildTurnFormData, formatImageBytes, IMAGE_ACCEPT, IMAGE_MAX_PER_TURN, type DraftImage } from "@/lib/image-attach"
import { DEFAULT_MAX_ISSUES, parseGitHubIssueRefInRepo, revalidateIssueDraft } from "@/lib/github-issue"
import { fetchHome } from "@/lib/home"
import { refreshProjects } from "@/lib/projects"
import { cn } from "@/lib/utils"

type DraftTextFile = {
  id: string
  name: string
  size: number
  content: string
}

type PromptBarSharedProps = {
  operator: boolean
  agent?: Agent | null
  onAgentSaved?: (saved: AgentSelection) => void
  onPreview?: (img: PreviewImage) => void
  inputId?: string
  textLabel?: string
  placeholder?: string
  disabled?: boolean
  disabledReason?: string
  /** Why adding pictures, files and issues is off (the factory they go to is unreachable); the words still send. */
  attachmentsOff?: string
  locked?: boolean
  lockedReason?: string
}

type PromptBarNewProps = PromptBarSharedProps & {
  mode: "new"
  projects: string[]
  team?: string
  projectRepos?: Record<string, string>
  projectMaxIssues?: Record<string, number>
  maxIssues?: number
  targetOverride?: RepoTarget | null
  onTargetOverrideConsumed?: () => void
  onConnectProject?: () => void
  onCreateProject?: () => void
  initialProject?: string
}

type PromptBarReplyProps = PromptBarSharedProps & {
  mode: "reply"
  lockedProject?: string
  replyActions?: ReactNode
  onEditIssues?: () => void
  issueCount?: number
  issueCap?: number
  note?: string | null
  onSubmitReply: (payload: { text: string; images: DraftImage[] }) => Promise<boolean>
}

export type PromptBarProps = PromptBarNewProps | PromptBarReplyProps

const textFilePattern = /\.(md|markdown|txt)$/i

function LockTip({ reason, className, children }: { reason: string | null; className: string; children: ReactNode }) {
  return (
    <Tooltip disabled={!reason}>
      <TooltipTrigger data-slot={reason ? undefined : "lock-tip"} render={<span className={className} />}>
        {children}
      </TooltipTrigger>
      <TooltipContent side="top">{reason}</TooltipContent>
    </Tooltip>
  )
}

export function PromptBar(props: PromptBarProps) {
  const {
    operator,
    agent = null,
    onAgentSaved,
    onPreview: onPreviewProp,
    inputId = props.mode === "new" ? "conversation-text" : "answer",
    textLabel = props.mode === "new" ? "What do you want?" : "Your answer",
    disabled = false,
    disabledReason,
    attachmentsOff,
    locked = false,
    lockedReason = "The factory is working on this. Buttons unlock when it finishes; you can keep typing.",
  } = props

  const navigate = useNavigate()
  const [text, setText] = useState("")
  const [files, setFiles] = useState<DraftTextFile[]>([])
  const [issues, setIssues] = useState<SelectedIssue[]>([])
  const [issueDraft, setIssueDraft] = useState("")
  const [issueTrayOpen, setIssueTrayOpen] = useState(false)
  const [repoCaps, setRepoCaps] = useState<Record<string, number>>({})
  const [issueError, setIssueError] = useState<string | null>(null)
  const [submitError, setSubmitError] = useState<string | null>(null)
  const [sending, setSending] = useState(false)
  const [localPreview, setLocalPreview] = useState<PreviewImage | null>(null)
  const [agentSelection, setAgentSelection] = useState<AgentSelection | null>(null)

  const newTargetProjects = props.mode === "new" ? props.projects : []
  const newProjectRepos = props.mode === "new" ? props.projectRepos : undefined
  const initialProject = props.mode === "new" ? props.initialProject : undefined
  const defaultTarget: RepoTarget =
    initialProject && newTargetProjects.includes(initialProject)
      ? { kind: "project", project: initialProject, repo: newProjectRepos?.[initialProject] }
      : { kind: "none" }
  const [target, setTarget] = useState<RepoTarget>(defaultTarget)
  const currentTarget = props.mode === "new" ? (props.targetOverride ?? target) : { kind: "none" as const }
  const effectiveTarget: RepoTarget =
    props.mode !== "new"
      ? { kind: "none" }
      : currentTarget.kind === "project"
        ? newTargetProjects.includes(currentTarget.project)
          ? { ...currentTarget, repo: newProjectRepos?.[currentTarget.project] ?? currentTarget.repo }
          : defaultTarget
        : currentTarget

  const activeRepo =
    effectiveTarget.kind === "repo"
      ? effectiveTarget.repo
      : effectiveTarget.kind === "project"
        ? effectiveTarget.repo
        : undefined
  const activeProject =
    effectiveTarget.kind === "project" || effectiveTarget.kind === "repo" ? effectiveTarget.project : undefined

  const maxIssuesProp = props.mode === "new" ? (props.maxIssues ?? DEFAULT_MAX_ISSUES) : DEFAULT_MAX_ISSUES
  const projectMaxIssues = props.mode === "new" ? props.projectMaxIssues : undefined
  const cap =
    (activeRepo ? repoCaps[activeRepo.toLowerCase()] : undefined) ??
    (activeProject ? projectMaxIssues?.[activeProject] : undefined) ??
    (maxIssuesProp > 0 ? maxIssuesProp : DEFAULT_MAX_ISSUES)

  const can = useCan().startConversation
  const blocked = disabled || sending || locked
  const lockReason = locked && !disabled ? lockedReason : null
  const draft = useDraftImages(blocked)
  const inFlight = useRef(false)
  const imageInputRef = useRef<HTMLInputElement>(null)
  const textInputRef = useRef<HTMLInputElement>(null)

  const mergedAttachmentText = files.reduce((acc, f) => withAttachment(acc, f.content), text).trim()
  const trimmedDraft = issueDraft.trim()
  const hasIssues = props.mode === "new" && (issues.length > 0 || Boolean(trimmedDraft))
  const canSubmit = !blocked && can.allowed && Boolean(mergedAttachmentText || hasIssues || draft.images.length > 0)

  const previewHandler = onPreviewProp ?? setLocalPreview
  const placeholderText =
    props.placeholder ??
    (props.mode === "new"
      ? hasIssues
        ? "Extra notes (optional)"
        : "Describe what to build or change"
      : disabledReason
        ? "Sending is off for your role"
        : disabled
        ? "The factory is working on this…"
        : locked
          ? "The factory is working — keep typing; sending unlocks when it finishes"
          : "Your answer")

  const addTextFiles = async (raw: readonly File[]) => {
    if (blocked || raw.length === 0) return
    const nextFiles: DraftTextFile[] = []
    for (const file of raw) {
      try {
        const content = await readAttachment(file)
        nextFiles.push({
          id: `${file.name}-${file.size}-${Date.now()}-${Math.random().toString(36).slice(2)}`,
          name: file.name,
          size: file.size,
          content,
        })
        toast.success(`${file.name} attached.`)
      } catch (err) {
        toast.error(err instanceof Error ? err.message : "The file could not be read.")
      }
    }
    if (nextFiles.length > 0) {
      setFiles((prev) => [...prev, ...nextFiles])
      setSubmitError(null)
    }
  }

  const handleDrop = (e: React.DragEvent) => {
    e.preventDefault()
    draft.dropProps.onDragLeave(e)
    if (blocked) return
    const dropped = Array.from(e.dataTransfer?.files ?? [])
    if (dropped.length === 0) return
    const textFiles = dropped.filter((f) => textFilePattern.test(f.name))
    const otherFiles = dropped.filter((f) => !textFilePattern.test(f.name))
    if (textFiles.length > 0) {
      void addTextFiles(textFiles)
    }
    if (otherFiles.length > 0) {
      draft.addFiles(otherFiles)
    }
  }

  const handleTargetChange = (next: RepoTarget) => {
    if (props.mode !== "new") return
    props.onTargetOverrideConsumed?.()
    setTarget(next)
    setSubmitError(null)
    setIssueError(null)
    const nextRepo = next.kind === "repo" ? next.repo : next.kind === "project" ? next.repo : undefined
    if (nextRepo && issues.length > 0) {
      const kept = issues.filter((item) => parseGitHubIssueRefInRepo(item.ref, nextRepo).error === null)
      if (kept.length !== issues.length) {
        setIssues(kept)
        toast.info(`Removed issues from another repository (now scoped to ${nextRepo}).`)
      }
    }
    if (nextRepo && trimmedDraft && parseGitHubIssueRefInRepo(trimmedDraft, nextRepo).error !== null) {
      setIssueDraft("")
    }
  }

  const submitForm = async () => {
    if (inFlight.current || blocked || !canSubmit) return

    if (props.mode === "reply") {
      inFlight.current = true
      setSending(true)
      try {
        const ok = await props.onSubmitReply({
          text: mergedAttachmentText,
          images: draft.images,
        })
        if (ok) {
          setText("")
          setFiles([])
          draft.clearImages()
        }
      } finally {
        setSending(false)
        inFlight.current = false
      }
      return
    }

    setSubmitError(null)

    const submitRepo =
      effectiveTarget.kind === "repo"
        ? effectiveTarget.repo
        : effectiveTarget.kind === "project"
          ? effectiveTarget.repo
          : undefined

    let issueField: string | string[] | undefined
    if (trimmedDraft && issues.length === 0) {
      const parsed = parseGitHubIssueRefInRepo(trimmedDraft, submitRepo)
      if (parsed.error !== null) {
        setIssueError(parsed.error)
        setIssueTrayOpen(true)
        return
      }
      issueField = trimmedDraft
    } else if (hasIssues) {
      if (submitRepo) {
        for (const item of issues) {
          const checked = parseGitHubIssueRefInRepo(item.ref, submitRepo)
          if (checked.error !== null) {
            setIssueError(checked.error)
            setIssueTrayOpen(true)
            return
          }
        }
      }
      const merged = mergeDraftIssue(issues, trimmedDraft, submitRepo, cap)
      if (merged.error !== null) {
        setIssueError(merged.error)
        setIssueTrayOpen(true)
        return
      }
      const [firstIssue] = merged.issues
      issueField = merged.issues.length === 1 && firstIssue ? firstIssue.ref : merged.issues.map((i) => i.ref)
    }

    const activeAgent = isValidAgent(agent) ? agent : null
    if (operator && activeAgent) {
      const selectedHarness = agentSelection?.harness ?? activeAgent.harness
      if (!isHarnessConnected(activeAgent, selectedHarness)) {
        setSubmitError(`${harnessLabel(selectedHarness)} is not connected. Connect it in Connections or choose another harness.`)
        return
      }
    }
    if (operator && agentSelection) {
      const modelErr = validateModelName(agentSelection.model)
      if (modelErr) {
        setSubmitError(modelErr)
        return
      }
    }

    inFlight.current = true
    setSending(true)
    try {
      const fields: Record<string, string | string[]> = {
        text: mergedAttachmentText,
        project: effectiveTarget.kind === "project" ? effectiveTarget.project : "",
      }
      if (effectiveTarget.kind === "repo") fields.repo = effectiveTarget.repo
      if (!activeProject && props.team) fields.team = props.team
      if (issueField !== undefined) fields.issue = issueField
      if (
        operator &&
        activeAgent &&
        agentSelection &&
        (agentSelection.harness !== activeAgent.harness ||
          agentSelection.model.trim() !== activeAgent.model ||
          agentSelection.thinking !== activeAgent.thinking)
      ) {
        fields.harness = agentSelection.harness
        fields.model = agentSelection.model.trim()
        fields.thinking = agentSelection.thinking
      }
      const payload = buildTurnFormData(fields, draft.images)
      const { id } = await api.post<{ id: string }>("/api/conversations", payload)
      draft.clearImages()
      setFiles([])
      setText("")
      void Promise.all([fetchHome().catch(() => undefined), refreshProjects()])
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

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault()
    void submitForm()
  }

  const hasChips = files.length > 0 || draft.images.length > 0 || (props.mode === "new" && !issueTrayOpen && issues.length > 0)
  const submitLabel = props.mode === "new" ? "Start" : "Send"
  const topVisible = props.mode === "new" || Boolean(props.lockedProject)

  return (
    <>
      <form
        onSubmit={handleSubmit}
        onDragOver={draft.dropProps.onDragOver}
        onDragLeave={draft.dropProps.onDragLeave}
        onDrop={handleDrop}
        className={cn(
          "bg-muted/40 dark:bg-muted/25 rounded-2xl border p-1.5 transition-shadow",
          draft.dragging && "ring-ring ring-2",
        )}
      >
        <input
          ref={imageInputRef}
          type="file"
          multiple
          accept={IMAGE_ACCEPT}
          aria-label="Choose image files"
          className="sr-only"
          tabIndex={-1}
          onChange={(e) => {
            const picked = Array.from(e.target.files ?? [])
            e.target.value = ""
            if (picked.length > 0) draft.addFiles(picked)
          }}
        />
        <input
          ref={textInputRef}
          type="file"
          multiple
          accept={attachAccept}
          aria-label="Choose text files"
          className="sr-only"
          tabIndex={-1}
          onChange={(e) => {
            const picked = Array.from(e.target.files ?? [])
            e.target.value = ""
            if (picked.length > 0) void addTextFiles(picked)
          }}
        />

        {topVisible && (
          <div className="flex flex-wrap items-center gap-1 px-1.5 pt-0.5 pb-1.5">
            {props.mode === "new" ? (
              <RepoPicker
                variant="inline"
                target={effectiveTarget}
                onChange={handleTargetChange}
                projects={props.projects}
                projectRepos={props.projectRepos}
                canConnect
                disabled={blocked}
                onConnectProject={props.onConnectProject}
                onCreateProject={props.onCreateProject}
              />
            ) : (
              props.lockedProject && (
                <Tip label={props.lockedProject}>
                  <span className="text-muted-foreground inline-flex h-6 max-w-44 items-center gap-1.5 px-1.5 font-mono text-xs">
                    <Folder className="size-3.5 shrink-0" aria-hidden />
                    <span className="truncate">{props.lockedProject}</span>
                  </span>
                </Tip>
              )
            )}
          </div>
        )}

        <div className="bg-card focus-within:ring-ring/30 rounded-xl border p-2.5 shadow-xs transition-shadow focus-within:ring-[3px]">
          {hasChips && (
            <div className="mb-2 flex flex-wrap gap-2">
              {files.map((f) => (
                <Badge key={f.id} variant="secondary" className="h-7 gap-1.5 pr-1 font-mono text-xs">
                  <FileText className="size-3.5 shrink-0" aria-hidden />
                  <span className="max-w-40 truncate">{f.name}</span>
                  <span className="text-muted-foreground font-sans text-[0.6875rem]">{formatImageBytes(f.size)}</span>
                  <button
                    type="button"
                    disabled={blocked}
                    onClick={() => setFiles((prev) => prev.filter((item) => item.id !== f.id))}
                    aria-label={`Remove ${f.name}`}
                    className="text-muted-foreground hover:text-foreground inline-flex size-5 items-center justify-center rounded-full"
                  >
                    <X className="size-3" aria-hidden />
                  </button>
                </Badge>
              ))}
              {props.mode === "new" &&
                !issueTrayOpen &&
                issues.map((iss) => (
                  <Badge key={iss.ref} variant="outline" className="h-7 gap-1.5 pr-1 font-mono text-xs">
                    <GithubLogo className="size-3.5 shrink-0" aria-hidden />
                    <span className="max-w-44 truncate">{iss.ref}</span>
                    <button
                      type="button"
                      disabled={blocked}
                      onClick={() => setIssues((prev) => prev.filter((item) => item.ref !== iss.ref))}
                      aria-label={`Remove ${iss.ref}`}
                      className="text-muted-foreground hover:text-foreground inline-flex size-5 items-center justify-center rounded-full"
                    >
                      <X className="size-3" aria-hidden />
                    </button>
                  </Badge>
                ))}
              <DraftImageStrip images={draft.images} disabled={blocked} onRemove={draft.removeImage} onPreview={previewHandler} />
            </div>
          )}

          {props.mode === "new" && issueTrayOpen && (
            <div className="bg-muted/30 mb-2 grid gap-2 rounded-lg border p-2.5">
              <div className="flex items-center justify-between gap-2">
                <span className="text-muted-foreground text-xs font-medium">GitHub issues</span>
                <button
                  type="button"
                  onClick={() => setIssueTrayOpen(false)}
                  aria-label="Hide issue picker"
                  className="text-muted-foreground hover:text-foreground text-xs underline underline-offset-2"
                >
                  Hide
                </button>
              </div>
              <IssuePicker
                repo={activeRepo}
                issues={issues}
                onChange={(next) => {
                  setIssues(next)
                  setIssueError(null)
                  setSubmitError(null)
                }}
                onCapChange={(repoSlug, nextCap) => {
                  setRepoCaps((prev) => ({ ...prev, [repoSlug.toLowerCase()]: nextCap }))
                }}
                draftValue={issueDraft}
                onDraftChange={(next) => {
                  setIssueDraft(next)
                  setSubmitError(null)
                  setIssueError((cur) => revalidateIssueDraft(next, cur, activeRepo))
                }}
                maxIssues={cap}
                inputId="conversation-issue"
                label="GitHub issue (optional)"
                externalError={issueError}
                disabled={blocked}
              />
            </div>
          )}

          <Label htmlFor={inputId} className="sr-only">
            {textLabel}
          </Label>
          <Textarea
            id={inputId}
            value={text}
            disabled={disabled}
            onChange={(e) => {
              setText(e.target.value)
              setSubmitError(null)
            }}
            onPaste={attachmentsOff ? undefined : draft.onPaste}
            onKeyDown={(e) => {
              if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && canSubmit && !blocked) {
                e.preventDefault()
                void submitForm()
              }
            }}
            rows={2}
            required={props.mode === "new" && !hasIssues && draft.images.length === 0 && files.length === 0}
            placeholder={placeholderText}
            className="max-h-64 min-h-14 resize-none border-0 bg-transparent px-1 py-1 shadow-none ring-0 focus-visible:ring-0 dark:bg-transparent"
          />

          {props.mode === "reply" && props.note && (
            <p role="note" className="text-muted-foreground px-1 pt-1 text-xs text-pretty">
              {props.note}
            </p>
          )}

          {submitError && (
            <Alert variant="destructive" className="mt-2">
              <WarningCircle aria-hidden />
              <AlertDescription>{submitError}</AlertDescription>
            </Alert>
          )}

          <div className="flex flex-wrap items-center justify-between gap-2 pt-1.5">
            <div className="flex min-w-0 items-center gap-1">
              <LockTip reason={lockReason} className="flex min-w-0 items-center gap-1">
              <DropdownMenu>
                <Tip label={attachmentsOff ?? "Add files, images, or GitHub issues"}>
                  <DropdownMenuTrigger
                    render={
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        disabled={blocked || Boolean(attachmentsOff)}
                        focusableWhenDisabled={Boolean(attachmentsOff)}
                        aria-label="Add attachment"
                        className="rounded-full"
                      />
                    }
                  >
                    <Plus className="size-4" aria-hidden />
                  </DropdownMenuTrigger>
                </Tip>
                <DropdownMenuContent align="start" className="w-52">
                  <DropdownMenuItem onClick={() => textInputRef.current?.click()}>
                    <FileText aria-hidden /> Add files (.md, .txt)
                  </DropdownMenuItem>
                  <DropdownMenuItem disabled={draft.images.length >= IMAGE_MAX_PER_TURN} onClick={() => imageInputRef.current?.click()}>
                    <ImageIcon aria-hidden /> Add images{draft.images.length > 0 ? ` (${draft.images.length}/${IMAGE_MAX_PER_TURN})` : ""}
                  </DropdownMenuItem>
                  {props.mode === "new" ? (
                    <DropdownMenuItem onClick={() => setIssueTrayOpen(true)}>
                      <GithubLogo aria-hidden /> Add GitHub issue
                    </DropdownMenuItem>
                  ) : (
                    props.onEditIssues && (
                      <DropdownMenuItem onClick={props.onEditIssues}>
                        <GithubLogo aria-hidden />{" "}
                        {(props.issueCount ?? 0) === 0
                          ? `Add issues (0/${props.issueCap ?? DEFAULT_MAX_ISSUES})`
                          : `Edit issues (${props.issueCount}/${props.issueCap ?? DEFAULT_MAX_ISSUES})`}
                      </DropdownMenuItem>
                    )
                  )}
                </DropdownMenuContent>
              </DropdownMenu>

              <AgentPicker
                operator={operator}
                agent={agent}
                value={agentSelection}
                onChange={setAgentSelection}
                onSaved={(saved) => {
                  setAgentSelection(saved)
                  onAgentSaved?.(saved)
                }}
                disabled={blocked}
                readOnly={props.mode === "reply"}
              />
              </LockTip>
            </div>

            <div className="ml-auto flex shrink-0 flex-wrap items-center gap-1.5">
              <LockTip reason={lockReason} className="flex flex-wrap items-center gap-1.5">
              {props.mode === "reply" && props.replyActions}
              <ModeSwitch compact disabled={blocked} />
              <Tip label={`${submitLabel} (Ctrl+Enter)`}>
                <Button
                  type="submit"
                  size="icon"
                  disabled={blocked || !canSubmit}
                  aria-busy={sending}
                  aria-label={submitLabel}
                  className="size-9 rounded-full"
                >
                  {sending ? <SpinnerGap className="size-4 animate-spin" aria-hidden /> : <ArrowUp className="size-4" weight="bold" aria-hidden />}
                </Button>
              </Tip>
              </LockTip>
            </div>
          </div>
        </div>
      </form>
      {disabledReason ? (
        <p role="status" className="text-muted-foreground mt-3 flex items-center gap-1.5 px-1 text-sm text-pretty">
          <span className="bg-muted-foreground/60 size-1.5 shrink-0 rounded-full" aria-hidden />
          {disabledReason}
        </p>
      ) : (
        !can.allowed && <ConnectGate reason="No AI connected" action="Connect" className="mt-3 px-1" />
      )}
      <ImagePreviewDialog image={localPreview} onClose={() => setLocalPreview(null)} />
    </>
  )
}
