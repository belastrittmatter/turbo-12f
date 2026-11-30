import { CheckCircle, PencilSimple, Sparkle } from "@phosphor-icons/react"
import { useState, type FormEvent } from "react"

import type { Form } from "@/api/client"
import type { ConversationPage } from "@/api/types"
import { ConnectGate, useCan } from "@/components/connect-gate"
import { InfoTip } from "@/components/ui-kit"
import { Markdown } from "@/components/markdown"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Spinner } from "@/components/optics/spinner"
import { Textarea } from "@/components/optics/textarea"
import { PlanOverview } from "@/components/plan-overview"
import { buildTurnFormData } from "@/lib/image-attach"
import { fetchHome } from "@/lib/home"
import { refreshProjects } from "@/lib/projects"
import type { RunAction } from "@/lib/use-actions"
import { cn } from "@/lib/utils"

/**
 * The plan in plain words with its confirm form and the "request a change" form. The conversation page and the
 * overview both show it, so the API calls live here once.
 */
export function Plan({
  d,
  id,
  pending,
  confirming,
  run,
  name,
  onNameChange,
  framed = true,
}: {
  d: ConversationPage
  id: string
  pending: boolean
  confirming: boolean
  run: RunAction
  name: string
  onNameChange: (v: string) => void
  /** False where the plan sits inside a card of its own already. */
  framed?: boolean
}) {
  const can = useCan()
  // A new project gets its repository from the confirming person's own GitHub; any build needs an AI.
  const newProject = Boolean(d.needsName) || (!d.project && !d.bound)
  const gate = !can.startConversation.allowed
    ? { reason: can.startConversation.reason ?? "Connect agy or omp under Your connections to start a conversation.", action: "Connect an AI" }
    : newProject && !can.createProject.allowed
      ? { reason: can.createProject.reason ?? "Connect GitHub under Your connections to create the project.", action: "Connect GitHub" }
      : null
  const [showFull, setShowFull] = useState(false)
  const [changing, setChanging] = useState(false)
  const [change, setChange] = useState("")
  const sendChange = async (e: FormEvent) => {
    e.preventDefault()
    const text = change.trim()
    if (!text) return
    if (await run(`/api/c/${id}/answer`, buildTurnFormData({ text: `Change the plan: ${text}` }, []), "Change request sent.")) {
      setChange("")
      setChanging(false)
    }
  }
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const form: Form = d.needsName ? { name } : {}
    if (d.access.run) form.autostart = "1"
    const notice = d.access.run ? "Confirmed. Setting up the project and starting the build." : "Confirmed. The work has started."
    if (await run(`/api/c/${id}/confirm`, form, notice)) {
      void Promise.all([fetchHome().catch(() => undefined), refreshProjects()])
    }
  }
  return (
    <Card
      className={cn(framed ? "border-foreground/20 gap-5 p-6 ring-2 ring-foreground/5 sm:p-7" : "gap-5 rounded-none border-0 bg-transparent p-0 shadow-none ring-0")}
      aria-labelledby="plan-title"
    >
      <div className="flex items-center gap-2">
        <Sparkle className="size-4" aria-hidden />
        <h2 id="plan-title" className="text-xl font-semibold tracking-tight">
          The plan in plain words
        </h2>
        <InfoTip label="The plan in plain words">The factory's plan, written without jargon. Read it and confirm only if it matches what you want.</InfoTip>
      </div>
      {d.plan ? (
        <>
          <PlanOverview plan={d.plan} />
          <div className="grid gap-2">
            <button
              type="button"
              aria-expanded={showFull}
              onClick={() => setShowFull((v) => !v)}
              className="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 w-fit rounded text-xs font-medium underline underline-offset-4 outline-none focus-visible:ring-2"
            >
              {showFull ? "Hide the full plan text" : "Read the full plan in plain words"}
            </button>
            {showFull && (
              <div className="bg-muted/30 rounded-xl border p-4">
                <Markdown>{d.plain ?? ""}</Markdown>
              </div>
            )}
          </div>
        </>
      ) : (
        <Markdown>{d.plain ?? ""}</Markdown>
      )}
      {d.access.acceptor ? (
        <div className="space-y-3">
          <form onSubmit={submit} className="bg-muted/50 flex flex-col gap-4 rounded-xl border p-4 sm:flex-row sm:items-end">
            {d.needsName && (
              <div className="grid flex-1 gap-1.5">
                <Label htmlFor="project-name">Name the project (lower-case, dashes)</Label>
                <Input
                  id="project-name"
                  value={name}
                  onChange={(e) => onNameChange(e.target.value)}
                  required
                  pattern="[a-z0-9][a-z0-9\-]{1,40}"
                  placeholder="bakery-blog"
                  autoComplete="off"
                  className="font-mono"
                />
              </div>
            )}
            <div className="flex flex-wrap items-center gap-2 sm:ml-auto">
              {d.access.editor && (
                <Button
                  type="button"
                  variant="outline"
                  size="lg"
                  className="h-10 px-4 text-sm"
                  disabled={pending}
                  aria-expanded={changing}
                  onClick={() => setChanging((v) => !v)}
                >
                  <PencilSimple aria-hidden /> Request a change
                </Button>
              )}
              <Button type="submit" size="lg" className="h-10 px-5 text-sm" disabled={pending || gate !== null} aria-busy={confirming}>
                {confirming ? <Spinner size="size-4" aria-hidden /> : <CheckCircle aria-hidden />}{" "}
                {d.access.run ? "Confirm & start build" : "This is right: start"}
              </Button>
            </div>
          </form>
          {gate && <ConnectGate reason={gate.reason} action={gate.action} />}
          {changing && (
            <form onSubmit={sendChange} className="grid gap-2 rounded-xl border p-4">
              <Label htmlFor="plan-change">What should change in the plan?</Label>
              <Textarea
                id="plan-change"
                rows={3}
                value={change}
                disabled={pending}
                onChange={(e) => setChange(e.target.value)}
                placeholder="For example: add a wishlist page, and leave out the newsletter."
              />
              <div className="flex justify-end gap-2">
                <Button type="button" variant="ghost" size="sm" disabled={pending} onClick={() => setChanging(false)}>
                  Cancel
                </Button>
                <Button type="submit" size="sm" disabled={pending || !change.trim()}>
                  Send change request
                </Button>
              </div>
            </form>
          )}
        </div>
      ) : (
        <p className="text-muted-foreground text-sm">The person who accepts this conversation confirms the plan.</p>
      )}
    </Card>
  )
}
