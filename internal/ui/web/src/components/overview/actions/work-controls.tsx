import { Pause, Play, Stop } from "@phosphor-icons/react"

import type { ConversationPage } from "@/api/types"
import { Confirm } from "@/components/confirm"
import { Button } from "@/components/optics/button"
import { Spinner } from "@/components/optics/spinner"
import { formatTime } from "@/lib/format"
import { useApp } from "@/lib/store"
import type { RunAction } from "@/lib/use-actions"

type Props = {
  d: ConversationPage
  id: string
  interrupted: boolean
  pendingPath: string | null
  run: RunAction
}

/** Pause and Stop while the factory is working on a reply or a build. Nothing is drawn when nothing is running. */
export function JobButtons({ d, id, pendingPath, run }: Omit<Props, "interrupted">) {
  const pending = pendingPath !== null
  const pausing = pendingPath === `/api/c/${id}/pause`
  if (!d.job) return null
  const allowed = d.job === "run" ? d.access.run : d.access.editor
  if (!allowed) return null
  return (
    <div className="flex gap-2">
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={pending}
        aria-busy={pausing}
        onClick={() => void run(`/api/c/${id}/pause`, {}, "Paused. Resume goes on from here.")}
      >
        {pausing ? <Spinner size="size-4" aria-hidden /> : <Pause aria-hidden />} Pause
      </Button>
      <Confirm
        trigger={
          <Button type="button" variant="outline" size="sm" disabled={pending}>
            <Stop aria-hidden /> Stop
          </Button>
        }
        title={d.job === "run" ? "Stop the build?" : "Stop this answer?"}
        description={
          d.job === "run"
            ? "The build ends now and cannot be resumed. Press Build it again later to start it from where the lanes stand."
            : "The factory stops writing this reply. You can send a new message afterwards."
        }
        confirmLabel="Stop"
        destructive
        disabled={pending}
        onConfirm={() => run(`/api/c/${id}/stop`, {}, "Stopped.")}
      />
    </div>
  )
}

/** What a paused, stopped or interrupted conversation says, with Resume where the person may press it. */
export function WorkStatus({ d, id, interrupted, pendingPath, run }: Props) {
  const pending = pendingPath !== null
  const resuming = pendingPath === `/api/c/${id}/resume`
  const me = useApp((s) => (s.session?.signedIn ? s.session.email : ""))
  const who = (by: string) => (by === me ? "you" : by)
  if (d.job) return null
  if (d.paused) {
    const allowed = d.paused.job === "run" ? d.access.run : d.access.editor
    const ending = d.working
    return (
      <div role="status" className="bg-card mb-2 flex flex-wrap items-center gap-2 rounded-xl border border-dashed px-3 py-2 text-sm">
        <Pause className="size-4 shrink-0" aria-hidden />
        <span className="flex-1 text-pretty">
          {d.paused.job === "run" ? "The build" : "The answer"} was paused by {who(d.paused.by)} at {formatTime(d.paused.at)}.
        </span>
        {allowed && (
          <Button type="button" size="sm" disabled={pending || ending} aria-busy={resuming} onClick={() => void run(`/api/c/${id}/resume`, {}, "Resumed.")}>
            {resuming ? <Spinner size="size-4" aria-hidden /> : <Play aria-hidden />} {ending ? "Pausing…" : "Resume"}
          </Button>
        )}
      </div>
    )
  }
  if (d.stopped) {
    return (
      <div role="status" className="text-muted-foreground mb-2 flex items-center gap-2 px-1 text-sm">
        <Stop className="size-4 shrink-0" aria-hidden />
        <span className="text-pretty">
          {d.stopped.job === "run" ? "The build was stopped" : "The answer was stopped"} by {who(d.stopped.by)} at {formatTime(d.stopped.at)}.
          {d.stopped.job === "run" ? " Press Build it to start it again." : " Send a new message to go on."}
        </span>
      </div>
    )
  }
  if (interrupted) {
    return (
      <div role="status" className="bg-card mb-2 flex flex-wrap items-center gap-2 rounded-xl border border-dashed px-3 py-2 text-sm">
        <Stop className="size-4 shrink-0" aria-hidden />
        <span className="flex-1 text-pretty">The factory stopped before it answered.</span>
        {d.access.editor && (
          <Button type="button" size="sm" disabled={pending} aria-busy={resuming} onClick={() => void run(`/api/c/${id}/resume`, {}, "Resumed.")}>
            {resuming ? <Spinner size="size-4" aria-hidden /> : <Play aria-hidden />} Resume
          </Button>
        )}
      </div>
    )
  }
  return null
}

/** Both, as the conversation page shows them: the buttons while it works, the status line otherwise. */
export function WorkControls(props: Props) {
  return props.d.job ? <JobButtons {...props} /> : <WorkStatus {...props} />
}

/** The conversation was cut off before it could answer: nothing paused it, nothing is running, the answer is still owed. */
export function isInterrupted(d: ConversationPage): boolean {
  return d.pending && !d.busy && d.job === "" && !d.paused && !d.stopped
}
