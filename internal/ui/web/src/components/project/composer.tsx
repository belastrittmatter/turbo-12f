import { Plus, WarningCircle } from "@phosphor-icons/react"
import { useRef, useState, type FormEvent } from "react"
import { useNavigate } from "react-router"

import { api } from "@/api/client"
import { ConnectGate, useCan } from "@/components/connect-gate"
import { AttachMarkdown } from "@/components/attach-markdown"
import { AttachImagesButton, DraftImageStrip, ImagePreviewDialog, type PreviewImage, useDraftImages } from "@/components/image-attachments"
import { IssuePicker, mergeDraftIssue, type SelectedIssue } from "@/components/issue-picker"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { Textarea } from "@/components/optics/textarea"
import { Tile } from "@/components/ui-kit"
import { withAttachment } from "@/lib/attach"
import { DEFAULT_MAX_ISSUES, parseGitHubIssueRefInRepo, revalidateIssueDraft } from "@/lib/github-issue"
import { buildTurnFormData } from "@/lib/image-attach"
import { cn } from "@/lib/utils"

/** Start a conversation on the project, with an optional GitHub issue and images. */
export function ProjectComposer({
  project,
  repoSlug,
  initialIssues,
  onCancel,
}: {
  project: string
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
  const can = useCan().startConversation
  const canSubmit = can.allowed && Boolean(trimmedText || hasIssues || draft.images.length > 0)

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
      const fields: Record<string, string | string[]> = { text: trimmedText, project }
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
      id="project-start"
      info={`Start a new conversation targeting ${project}.`}
      title={`Start a conversation on ${project}`}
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
          inputId="project-conversation-issue"
          label="GitHub issue (optional)"
          externalError={issueError}
          disabled={sending}
        />
        <Label htmlFor="project-conversation-text" className="sr-only">
          What do you want to change on {project}?
        </Label>
        <Textarea
          id="project-conversation-text"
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
              : `Describe what to build or change on ${project}, or attach images`
          }
        />
        <DraftImageStrip images={draft.images} disabled={sending} onRemove={draft.removeImage} onPreview={setPreview} />
        {submitError && (
          <Alert variant="destructive">
            <WarningCircle aria-hidden />
            <AlertDescription>{submitError}</AlertDescription>
          </Alert>
        )}
        {!can.allowed && <ConnectGate reason={can.reason ?? "Connect agy or omp under Your connections to start a conversation."} action="Connect an AI" />}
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
