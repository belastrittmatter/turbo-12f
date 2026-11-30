import {
  ArrowRight,
  Bug,
  CaretDown,
  CaretRight,
  Eye,
  FlowArrow,
  Hammer,
  Images,
  Pause,
  Rocket,
  Sparkle,
  TerminalWindow,
} from "@phosphor-icons/react"
import { type ReactNode, useEffect, useRef, useState } from "react"
import { Link } from "react-router"

import type { ConversationPage, VisualPair } from "@/api/types"
import { FailedBanner } from "@/components/banners"
import { Confirm } from "@/components/confirm"
import { FactoryDiagram } from "@/components/factory-diagram"
import { Markdown } from "@/components/markdown"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { Dialog, DialogDescription, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Spinner } from "@/components/optics/spinner"
import { PartRow } from "@/components/part-row"
import { stateInfo, toneClasses } from "@/components/status"
import { formatDuration, formatTime } from "@/lib/format"
import { requestPath, sectionPath } from "@/lib/request-tabs"
import type { RunAction } from "@/lib/use-actions"
import { cn } from "@/lib/utils"

export function LiveActivityCard({ d, children }: { d: ConversationPage; children?: ReactNode }) {
  const working = Boolean(d.job) || d.busy || d.building || d.working || Boolean(d.activity)
  const [open, setOpen] = useState(false)
  const [nowSec, setNowSec] = useState(() => Math.floor(Date.now() / 1000))
  const logRef = useRef<HTMLDivElement>(null)

  const startedAt = d.activity?.startedAt ?? 0
  useEffect(() => {
    if (!working || !startedAt) return
    const timer = setInterval(() => setNowSec(Math.floor(Date.now() / 1000)), 1000)
    return () => clearInterval(timer)
  }, [working, startedAt])

  const lines = d.activity?.lines ?? []
  useEffect(() => {
    if (open && logRef.current) {
      logRef.current.scrollTop = logRef.current.scrollHeight
    }
  }, [lines.length, open])

  if (!working) return null

  const label =
    d.activity?.label ??
    ((d.building || d.job === "run")
      ? "Factory build is running"
      : d.job === "ask"
        ? "The factory is drafting a reply"
        : "The factory is working on this")
  const detail = d.activity?.detail
  const elapsed = startedAt > 0 ? Math.max(0, nowSec - startedAt) : 0
  const recentEvents = d.recent.slice(-5)

  return (
    <Card className="border-info/30 bg-info/[0.03] gap-2 px-3 py-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div role="status" className="flex min-w-0 items-center gap-2.5">
          <Spinner size="size-4" className="shrink-0 text-info" aria-hidden />
          <div className="min-w-0">
            <p className="text-sm font-medium">{label}</p>
            {detail && detail !== label && <p className="text-muted-foreground wrap-anywhere text-xs">{detail}</p>}
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {children}
          {elapsed > 0 && (
            <Badge variant="outline" className="font-mono text-xs tabular-nums">
              {formatDuration(elapsed)}
            </Badge>
          )}
          <Button type="button" variant="ghost" size="xs" aria-expanded={open} onClick={() => setOpen((v) => !v)}>
            <TerminalWindow className="size-3.5" aria-hidden />
            {open ? "Hide details" : "Show details"}
          </Button>
        </div>
      </div>

      {open && (
        <div ref={logRef} className="bg-background/90 max-h-56 overflow-y-auto rounded-lg border px-3 py-2 text-xs">
          {lines.length > 0 ? (
            <ul className="space-y-1 font-mono text-[0.75rem] leading-relaxed">
              {lines.map((line, i) => (
                <li key={`${i}-${line.slice(0, 24)}`} className="text-foreground/90 break-words">
                  {line}
                </li>
              ))}
            </ul>
          ) : recentEvents.length > 0 ? (
            <ul className="space-y-1">
              {recentEvents.map((ev) => (
                <li key={ev.seq} className="text-muted-foreground flex items-baseline justify-between gap-2">
                  <span className="truncate">{ev.text || ev.type}</span>
                  <span className="shrink-0 font-mono text-[0.6875rem]">{formatTime(ev.ts)}</span>
                </li>
              ))}
            </ul>
          ) : (
            <p className="text-muted-foreground">Waiting for the next step update…</p>
          )}
        </div>
      )}
    </Card>
  )
}

export function ConfirmedPlanCard({ d }: { d: ConversationPage }) {
  const defaultOpen = !d.building && d.lanes.length === 0
  const [open, setOpen] = useState(defaultOpen)
  if (!d.confirmed || !d.confirmedPlain) return null
  return (
    <Card className="gap-3 p-4">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className="flex w-full items-center justify-between gap-2 text-left outline-none"
      >
        <div className="flex min-w-0 items-center gap-2">
          <Sparkle className="size-4 shrink-0 text-success" aria-hidden />
          <span className="font-medium text-sm">Confirmed plan</span>
          <Badge variant="outline" className="text-xs">
            Confirmed by {d.confirmed}
          </Badge>
        </div>
        {open ? <CaretDown className="text-muted-foreground size-4 shrink-0" aria-hidden /> : <CaretRight className="text-muted-foreground size-4 shrink-0" aria-hidden />}
      </button>
      {open && (
        <div className="border-t pt-3">
          <Markdown>{d.confirmedPlain}</Markdown>
        </div>
      )}
    </Card>
  )
}

const releaseText: Record<ConversationPage["release"]["state"], string> = {
  none: "Nothing to release yet",
  red: "Not ready to release",
  green: "Ready to release",
  delivered: "Released",
}

export function DeliveryWorkspace({
  d,
  id,
  detailed,
  pending,
  working,
  needsYou = false,
  run,
  onRefetch,
}: {
  d: ConversationPage
  id: string
  detailed: boolean
  pending: boolean
  working: boolean
  needsYou?: boolean
  run: RunAction
  onRefetch: () => void
}) {
  const [previewPair, setPreviewPair] = useState<VisualPair | null>(null)
  const show = Boolean(d.confirmed) || d.bound || d.lanes.length > 0 || d.activity?.action === "confirm"
  if (!show) return null

  const anyDone = d.lanes.some((l) => stateInfo(l.state).tone === "success")
  const releaseNotYet = d.release.state === "red" && !anyDone
  const gateTone = d.release.state === "red" ? toneClasses.danger : d.release.state === "none" ? toneClasses.neutral : toneClasses.success
  const pairs = d.pairs ?? []
  const evidenceUrl = (name: string) => `/api/c/${id}/evidence/${encodeURIComponent(name)}`

  return (
    <div className="space-y-4">
      <Card className="gap-4 p-5">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0 space-y-1">
            <p className="text-muted-foreground text-xs font-medium">Current status</p>
            {!needsYou && <p className="text-xl font-medium leading-snug text-balance sm:text-2xl">{d.now || "Setting up the build."}</p>}
          </div>
          <Badge variant="secondary" className="h-6 px-2.5 text-xs capitalize">
            {d.state}
          </Badge>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {d.access.run && d.bound && !working && !needsYou && d.release.state !== "delivered" && (
            <Button size="sm" disabled={pending} onClick={() => void run(`/api/c/${id}/build`, {}, "The build has started.")}>
              <Hammer aria-hidden /> {d.lanes.length > 0 ? "Continue build" : "Build it"}
            </Button>
          )}
          {d.bound &&
            (d.preview.running ? (
              <Button variant="outline" size="sm" nativeButton={false} render={<a href={d.preview.url} target="_blank" rel="noopener noreferrer" />}>
                <Eye aria-hidden /> Open preview
              </Button>
            ) : d.preview.other ? (
              <span className="text-muted-foreground text-xs">A preview of {d.preview.other} holds the port.</span>
            ) : (
              <Button variant="outline" size="sm" disabled={pending} onClick={() => void run(`/api/c/${id}/preview`, {}, "The preview is starting.")}>
                <Eye aria-hidden /> Open preview
              </Button>
            ))}
          <Link
            to={requestPath(id, "progress", detailed)}
            className="text-muted-foreground hover:text-foreground inline-flex items-center gap-1 px-2 py-1 text-xs underline-offset-4 hover:underline"
          >
            Full progress <ArrowRight className="size-3" aria-hidden />
          </Link>
          <Link
            to={requestPath(id, "overview", detailed)}
            className="text-muted-foreground hover:text-foreground inline-flex items-center gap-1 px-2 py-1 text-xs underline-offset-4 hover:underline"
          >
            Overview <ArrowRight className="size-3" aria-hidden />
          </Link>
        </div>

        <FailedBanner
          failed={d.preview.failed}
          lead="The preview did not start"
          phase="preview"
          onRetry={d.bound ? () => void run(`/api/c/${id}/preview`, {}, "The preview is starting.") : undefined}
          retryDisabled={pending}
        />

        {releaseNotYet && (
          <div className="border-t pt-3">
            <p className="text-muted-foreground flex items-center gap-2 text-sm font-medium">
              <span aria-hidden className={cn("size-2.5 rounded-full opacity-40", toneClasses.neutral.dot)} />
              Release: not yet
            </p>
          </div>
        )}

        {d.release.state !== "none" && !releaseNotYet && (
          <div className="space-y-3 border-t pt-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <p className="flex items-center gap-2 text-sm font-medium">
                <span aria-hidden className={cn("size-2.5 rounded-full", gateTone.dot)} />
                {releaseText[d.release.state]}
                {d.release.standing && <span className="text-muted-foreground font-normal">· {d.release.standing}</span>}
              </p>
              <div className="flex flex-wrap items-center gap-2">
                {d.bound && (
                  <Button render={<Link to={sectionPath(id, "release", "bugbash", detailed)} />} nativeButton={false} variant="ghost" size="sm">
                    <Bug aria-hidden /> Bug bash
                  </Button>
                )}
                <Button render={<Link to={requestPath(id, "release", detailed)} />} nativeButton={false} variant="ghost" size="sm">
                  <Images aria-hidden /> Visuals & sign-off
                </Button>
              </div>
            </div>

            {d.release.reasons.length > 0 && (
              <ul className="text-muted-foreground list-disc space-y-0.5 pl-5 text-xs">
                {d.release.reasons.slice(0, 3).map((r) => (
                  <li key={r} className="text-pretty">
                    {r}
                  </li>
                ))}
              </ul>
            )}

            {(d.releaseActions.canSignOff || d.releaseActions.canRelease || d.releaseActions.canHold || d.project) && (
              <div className="flex flex-wrap items-center gap-2">
                {d.releaseActions.canSignOff && (
                  <Button size="sm" disabled={pending} onClick={() => void run(`/api/c/${id}/signoff`, {}, "Signed off.")}>
                    Sign off
                  </Button>
                )}
                {d.releaseActions.canHold && (
                  <Confirm
                    trigger={
                      <Button variant="outline" size="sm" disabled={pending}>
                        <Pause aria-hidden /> Hold
                      </Button>
                    }
                    title="Hold back this release?"
                    description="Explain why this change should wait before releasing."
                    confirmLabel="Hold back"
                    field={{ label: "Why hold?" }}
                    disabled={pending}
                    onConfirm={(why) => run(`/api/c/${id}/hold`, { why }, "Held back.")}
                  />
                )}
                {d.project && (
                  <Button
                    variant={d.releaseActions.canRelease ? "default" : "outline"}
                    size="sm"
                    nativeButton={false}
                    render={<Link to={`/p/${encodeURIComponent(d.project)}#project-release`} />}
                  >
                    <Rocket aria-hidden /> Manage release on {d.project}
                  </Button>
                )}
              </div>
            )}
            {d.project && (
              <p className="text-muted-foreground text-xs">
                Production releases are managed at the project level in{" "}
                <Link to={`/p/${encodeURIComponent(d.project)}#project-release`} className="font-mono underline underline-offset-2">
                  {d.project}
                </Link>
                .
              </p>
            )}
          </div>
        )}
      </Card>

      {pairs.length > 0 && (
        <Card className="gap-3 p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2 text-sm font-medium">
              <Images className="text-muted-foreground size-4" aria-hidden />
              Session visual snapshots ({pairs.length})
            </div>
            <Link
              to={requestPath(id, "release", detailed)}
              className="text-muted-foreground hover:text-foreground inline-flex items-center gap-1 text-xs underline-offset-4 hover:underline"
            >
              Full before/after diff <ArrowRight className="size-3" aria-hidden />
            </Link>
          </div>
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {pairs.map((p, idx) => {
              const imgName = p.after || p.before
              return (
                <div key={`${p.what}-${idx}`} className="bg-muted/30 flex flex-col gap-2 rounded-lg border p-2.5">
                  <button
                    type="button"
                    onClick={() => setPreviewPair(p)}
                    className="bg-muted focus-visible:ring-ring/50 block aspect-[4/3] w-full cursor-zoom-in overflow-hidden rounded border outline-none focus-visible:ring-2"
                    aria-label={`Inspect snapshot: ${p.what}`}
                  >
                    {imgName ? (
                      <img src={evidenceUrl(imgName)} alt={p.what} loading="lazy" className="size-full object-contain" />
                    ) : null}
                  </button>
                  <div className="flex items-center justify-between gap-2 text-xs">
                    <span className="truncate font-medium">{p.screen || p.what}</span>
                    {p.before && p.after && <Badge variant="outline" className="text-[0.625rem]">Before/After</Badge>}
                  </div>
                </div>
              )
            })}
          </div>
          <Dialog open={previewPair !== null} onOpenChange={(o) => !o && setPreviewPair(null)}>
            <DialogPopup className="sm:max-w-5xl" containerClassName="gap-3 pb-5 sm:max-w-5xl">
              <DialogHeader>
                <DialogTitle>{previewPair?.what}</DialogTitle>
                <DialogDescription>Visual snapshot captured during this conversation.</DialogDescription>
              </DialogHeader>
              {previewPair && (
                <div className="grid gap-3 sm:grid-cols-2">
                  {previewPair.before && (
                    <figure>
                      <figcaption className="text-muted-foreground mb-1 text-xs font-medium uppercase">Before</figcaption>
                      <img
                        src={evidenceUrl(previewPair.before)}
                        alt={`${previewPair.what} before`}
                        className="mx-auto max-h-[60dvh] w-auto max-w-full rounded border bg-white object-contain"
                      />
                    </figure>
                  )}
                  {previewPair.after && (
                    <figure>
                      <figcaption className="text-muted-foreground mb-1 text-xs font-medium uppercase">After</figcaption>
                      <img
                        src={evidenceUrl(previewPair.after)}
                        alt={`${previewPair.what} after`}
                        className="mx-auto max-h-[60dvh] w-auto max-w-full rounded border bg-white object-contain"
                      />
                    </figure>
                  )}
                </div>
              )}
            </DialogPopup>
          </Dialog>
        </Card>
      )}

      <Card className="gap-3 p-4">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-sm font-medium">
            <FlowArrow className="text-muted-foreground size-4" aria-hidden />
            Live pipeline
          </div>
          <Link
            to={`${requestPath(id, "progress", detailed)}#flow`}
            className="text-muted-foreground hover:text-foreground inline-flex items-center gap-1 text-xs underline-offset-4 hover:underline"
          >
            Open full map <ArrowRight className="size-3" aria-hidden />
          </Link>
        </div>
        <FactoryDiagram id={id} detailed={detailed} variant="preview" onSeqAdvance={onRefetch} />
      </Card>

      {d.lanes.length > 0 && (
        <Card className="gap-3 p-4">
          <div className="flex items-center justify-between gap-2">
            <span className="text-sm font-medium">Parts ({d.lanes.length})</span>
            <Link
              to={requestPath(id, "progress", detailed)}
              className="text-muted-foreground hover:text-foreground inline-flex items-center gap-1 text-xs underline-offset-4 hover:underline"
            >
              Details <ArrowRight className="size-3" aria-hidden />
            </Link>
          </div>
          <ul className="grid gap-2 sm:grid-cols-2">
            {d.lanes.map((l) => (
              <PartRow key={l.lane} title={l.title} lane={l.lane} state={l.state} reason={l.reason} />
            ))}
          </ul>
        </Card>
      )}
    </div>
  )
}
