import { Bug, CheckCircle } from "@phosphor-icons/react"
import { useEffect, useId, useMemo, useState, type KeyboardEvent, type SyntheticEvent } from "react"
import { useLocation } from "react-router"

import { api, ApiError } from "@/api/client"
import { AttachImagesButton, DraftImageStrip, ImagePreviewDialog, useDraftImages, type PreviewImage } from "@/components/image-attachments"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Label } from "@/components/optics/label"
import { Textarea } from "@/components/optics/textarea"
import { feedbackContext, feedbackFields, FEEDBACK_LIMITS, type FeedbackContext } from "@/lib/feedback"
import { useFeedbackDialog } from "@/lib/feedback-dialog"
import { parseNavPath, useConversationProject } from "@/lib/nav-context"
import { useApp } from "@/lib/store"
import { useTeamScope } from "@/lib/team-scope"

const newKey = () => (typeof crypto.randomUUID === "function" ? crypto.randomUUID() : `f-${Date.now().toString(36)}${Math.random().toString(36).slice(2, 8)}`)

/** What the report will carry, read when the dialog opens so the person sees exactly what is sent. */
function useFeedbackContext(open: boolean): FeedbackContext {
  const { pathname } = useLocation()
  const nav = parseNavPath(pathname)
  const conversation = nav.kind === "conversation" ? nav.id : ""
  const owner = useConversationProject(conversation || null)
  const team = useTeamScope().current?.slug ?? ""
  const version = useApp((s) => (s.session?.signedIn ? (s.session.version ?? "") : ""))
  const project = nav.kind === "project" ? nav.project : owner
  return useMemo(
    () =>
      feedbackContext({ pathname, conversation, project, team, version, now: new Date(), ua: navigator.userAgent, width: window.innerWidth, height: window.innerHeight }),
    // read once per opening: a report describes the screen it was opened on, even if the page moves underneath
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [open],
  )
}

const rows = (c: FeedbackContext, detail: string): [string, string, boolean][] =>
  [
    ["Page", c.page, true],
    ["Conversation", c.conversation, true],
    ["Project", c.project, true],
    ["Team", c.team, true],
    ["Screen said", detail, false],
    ["Version", c.version || "development build", true],
    ["Browser", c.browser, false],
    ["Time", c.shownTime, false],
  ].filter(([, v]) => v) as [string, string, boolean][]

/** The one Feedback dialog of the app, mounted in the shell and opened from the account menu, the command menu and the "Report a problem" links. */
export function FeedbackDialog() {
  const { open, detail, hide } = useFeedbackDialog()
  const context = useFeedbackContext(open)
  const ids = useId()
  const [wentWrong, setWentWrong] = useState("")
  const [goal, setGoal] = useState("")
  const [suggestion, setSuggestion] = useState("")
  const [working, setWorking] = useState(false)
  const [error, setError] = useState("")
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})
  const [sent, setSent] = useState(false)
  const [key, setKey] = useState(newKey)
  const [preview, setPreview] = useState<PreviewImage | null>(null)
  const shots = useDraftImages(working)

  const setMounted = useFeedbackDialog((s) => s.setMounted)
  useEffect(() => {
    setMounted(true)
    return () => setMounted(false)
  }, [setMounted])

  useEffect(() => {
    if (open) setSent(false)
  }, [open])

  const submit = async (e?: SyntheticEvent) => {
    e?.preventDefault()
    if (working) return
    const missing: Record<string, string> = {}
    if (wentWrong.trim() === "") missing.wentWrong = "Say what went wrong."
    if (goal.trim() === "") missing.goal = "Say what you were trying to do."
    setFieldErrors(missing)
    if (Object.keys(missing).length > 0) {
      setError("")
      return
    }
    setWorking(true)
    setError("")
    try {
      const form = new FormData()
      for (const [k, v] of Object.entries(feedbackFields({ wentWrong, goal, suggestion }, context, key, detail))) form.set(k, v)
      for (const img of shots.images) form.append("images", img.file, img.name)
      await api.post("/api/feedback", form)
      setWentWrong("")
      setGoal("")
      setSuggestion("")
      setKey(newKey())
      shots.clearImages()
      setSent(true)
    } catch (err) {
      // the text stays: the same key makes a retry of a report that did arrive harmless
      setError(err instanceof ApiError ? err.message : "The report was not sent. Try again.")
      if (err instanceof ApiError && err.fields) setFieldErrors(err.fields)
    } finally {
      setWorking(false)
    }
  }

  const onKey = (e: KeyboardEvent<HTMLFormElement>) => {
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) void submit()
  }

  return (
    <>
      <Dialog
        open={open}
        onOpenChange={(next) => {
          if (working) return
          if (!next) {
            setError("")
            setFieldErrors({})
            hide()
          }
        }}
      >
        <DialogPopup containerClassName="max-w-lg gap-5">
          {sent ? (
            <div className="grid gap-4" role="status">
              <DialogHeader>
                <DialogTitle className="flex items-center gap-2">
                  <CheckCircle className="text-success size-5 shrink-0" weight="fill" aria-hidden /> Report sent
                </DialogTitle>
                <DialogDescription className="text-pretty">Thank you. The team reads every report.</DialogDescription>
              </DialogHeader>
              <DialogFooter>
                <Button type="button" variant="outline" onClick={() => setSent(false)}>
                  Send another
                </Button>
                <DialogClose render={<Button type="button" />}>Done</DialogClose>
              </DialogFooter>
            </div>
          ) : (
            <form onSubmit={(e) => void submit(e)} onKeyDown={onKey} onPaste={shots.onPaste} className="grid gap-4" {...shots.dropProps}>
              <DialogHeader>
                <DialogTitle className="flex items-center gap-2">
                  <Bug className="size-5 shrink-0" aria-hidden /> Report a problem
                </DialogTitle>
                <DialogDescription className="text-pretty">Tell us what happened. Anyone on the team can send this.</DialogDescription>
              </DialogHeader>
              <div className="grid gap-1.5">
                <Label htmlFor={`${ids}-went`}>What went wrong?</Label>
                <Textarea
                  id={`${ids}-went`}
                  value={wentWrong}
                  onChange={(e) => setWentWrong(e.target.value)}
                  rows={3}
                  maxLength={FEEDBACK_LIMITS.wentWrong}
                  autoFocus
                  aria-required="true"
                  aria-invalid={fieldErrors.wentWrong !== undefined}
                  aria-describedby={fieldErrors.wentWrong ? `${ids}-went-error` : undefined}
                  disabled={working}
                />
                {fieldErrors.wentWrong && (
                  <p id={`${ids}-went-error`} className="text-danger text-xs">
                    {fieldErrors.wentWrong}
                  </p>
                )}
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor={`${ids}-goal`}>What were you trying to do?</Label>
                <Textarea
                  id={`${ids}-goal`}
                  value={goal}
                  onChange={(e) => setGoal(e.target.value)}
                  rows={2}
                  maxLength={FEEDBACK_LIMITS.goal}
                  aria-required="true"
                  aria-invalid={fieldErrors.goal !== undefined}
                  aria-describedby={fieldErrors.goal ? `${ids}-goal-error` : undefined}
                  disabled={working}
                />
                {fieldErrors.goal && (
                  <p id={`${ids}-goal-error`} className="text-danger text-xs">
                    {fieldErrors.goal}
                  </p>
                )}
              </div>
              <div className="grid gap-1.5">
                <div className="flex flex-wrap items-baseline gap-x-2">
                  <Label htmlFor={`${ids}-fix`}>How would you fix it?</Label>
                  <span className="text-muted-foreground text-xs">Optional</span>
                </div>
                <Textarea id={`${ids}-fix`} value={suggestion} onChange={(e) => setSuggestion(e.target.value)} rows={2} maxLength={FEEDBACK_LIMITS.suggestion} disabled={working} />
              </div>
              <div className="grid gap-2">
                <div className="flex flex-wrap items-baseline gap-x-2">
                  <Label>Pictures</Label>
                  <span className="text-muted-foreground text-xs">Optional. Paste, drop or choose up to five.</span>
                </div>
                <DraftImageStrip images={shots.images} disabled={working} onRemove={shots.removeImage} onPreview={setPreview} />
                <div className="-ml-2">
                  <AttachImagesButton disabled={working} count={shots.images.length} onFiles={shots.addFiles} />
                </div>
              </div>
              <section aria-label="Sent with your report" className="bg-muted/40 grid gap-1.5 rounded-lg border px-3 py-2.5">
                <h3 className="text-muted-foreground text-xs font-medium">Sent with your report</h3>
                <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-xs">
                  {rows(context, detail).map(([label, value, mono]) => (
                    <div key={label} className="col-span-2 grid grid-cols-subgrid">
                      <dt className="text-muted-foreground">{label}</dt>
                      <dd className={mono ? "font-mono break-all" : "break-words"}>{value}</dd>
                    </div>
                  ))}
                </dl>
              </section>
              {error && (
                <Alert variant="destructive">
                  <AlertDescription>{error}</AlertDescription>
                </Alert>
              )}
              <DialogFooter>
                <DialogClose render={<Button type="button" variant="outline" disabled={working} />}>Cancel</DialogClose>
                <Button type="submit" disabled={working} aria-busy={working}>
                  {working ? "Sending…" : "Send report"}
                </Button>
              </DialogFooter>
            </form>
          )}
        </DialogPopup>
      </Dialog>
      <ImagePreviewDialog image={preview} onClose={() => setPreview(null)} />
    </>
  )
}

/** A quiet "Report a problem" button for a blocker or an error card. `detail` is what the card said, attached to the report. */
export function ReportProblemLink({ detail = "", className }: { detail?: string; className?: string }) {
  const show = useFeedbackDialog((s) => s.show)
  const mounted = useFeedbackDialog((s) => s.mounted)
  if (!mounted) return null
  return (
    <Button type="button" variant="ghost" size="sm" className={className} onClick={() => show(detail.slice(0, 1000))}>
      <Bug aria-hidden /> Report a problem
    </Button>
  )
}
