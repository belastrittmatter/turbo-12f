import { CaretDown, CaretRight, Eye, Hammer, Rocket, Sparkle, TerminalWindow } from "@phosphor-icons/react"
import { type ReactNode, useEffect, useRef, useState } from "react"
import { Link } from "react-router"

import type { ConversationPage } from "@/api/types"
import { FailedBanner } from "@/components/banners"
import { Markdown } from "@/components/markdown"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { Spinner } from "@/components/optics/spinner"
import { Tip } from "@/components/optics/tooltip"
import { SnapshotStrip } from "@/components/signoff/snapshot-strip"
import { TryOnline } from "@/components/project/try-online"
import { plainReasons } from "@/components/signoff/verdict"
import { ReleaseButtons } from "@/components/signoff/verdict-card"
import { nowTone, StatusDot, stateInfo, type Tone } from "@/components/status"
import { Tile } from "@/components/ui-kit"
import { formatDuration, formatNumber, formatTime } from "@/lib/format"
import { requestPath } from "@/lib/request-tabs"
import type { RunAction } from "@/lib/use-actions"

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
  const by = `Confirmed by ${d.confirmed}`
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
          <span className="font-medium text-sm">Plan</span>
          <Tip label={by}>
            <span className="text-muted-foreground truncate text-xs">{by}</span>
          </Tip>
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

const release: Record<ConversationPage["release"]["state"], { word: string; tone: Tone }> = {
  none: { word: "Nothing to release yet", tone: "neutral" },
  red: { word: "Not ready", tone: "warn" },
  green: { word: "Ready to release", tone: "success" },
  delivered: { word: "Released", tone: "success" },
}

const sentence = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)

/** The conversation's state as a dot and a word. A state the lanes do not know gets its colour from the "now" line. */
function stateTone(d: ConversationPage): Tone {
  if (d.waitPaused) return "neutral"
  const info = stateInfo(d.state)
  return info.rank < stateInfo("").rank ? info.tone : nowTone(d.now)
}

export function DeliveryWorkspace({
  d,
  id,
  detailed,
  pending,
  working,
  needsYou = false,
  run,
}: {
  d: ConversationPage
  id: string
  detailed: boolean
  pending: boolean
  working: boolean
  needsYou?: boolean
  run: RunAction
}) {
  const show = Boolean(d.confirmed) || d.bound || d.lanes.length > 0 || d.activity?.action === "confirm"
  if (!show) return null

  const ready = d.lanes.filter((l) => stateInfo(l.state).tone === "success").length
  const releaseNotYet = d.release.state === "red" && ready === 0
  const look = releaseNotYet ? { word: "Not yet", tone: "neutral" as Tone } : release[d.release.state]
  const word = d.release.state === "red" && d.release.standing && !releaseNotYet ? sentence(d.release.standing) : look.word
  const reasons = d.release.state === "red" && !releaseNotYet ? plainReasons(d.release.reasons, id) : []
  const pairs = d.pairs ?? []
  const signoff = requestPath(id, "release", detailed)
  const projectRelease = d.project ? `/p/${encodeURIComponent(d.project)}#project-release` : ""
  const manage = `Manage release on ${d.project}`

  return (
    <div className="space-y-4">
      <Tile id="status" title="Status" to={requestPath(id, "overview", detailed)}>
        <div className="space-y-1">
          <p className="flex items-center gap-2 text-sm font-medium">
            <StatusDot tone={stateTone(d)} />
            <span className="capitalize">{d.waitPaused ? "Paused" : d.state}</span>
          </p>
          {!needsYou && <p className="text-muted-foreground text-sm text-pretty">{d.now || "Setting up the build."}</p>}
          {d.lanes.length > 0 && (
            <p className="text-muted-foreground text-xs">
              Parts <span className="text-foreground font-medium tabular-nums">{formatNumber(ready)}/{formatNumber(d.lanes.length)}</span> ready
            </p>
          )}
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
                <Eye aria-hidden /> Open the test site
              </Button>
            ) : d.preview.other ? (
              <span className="text-muted-foreground text-xs">{d.preview.other} holds the test site.</span>
            ) : (
              <Button variant="outline" size="sm" disabled={pending} onClick={() => void run(`/api/c/${id}/preview`, {}, "The test site is starting.")}>
                <Eye aria-hidden /> Start the test site
              </Button>
            ))}
        </div>

        {d.bound && d.trySite && (
          <TryOnline site={d.trySite} pending={pending} onPublish={() => void run(`/api/c/${id}/try`, {}, "Publishing the test site. It takes a few minutes.")} />
        )}

        <FailedBanner
          failed={d.preview.failed}
          lead="The test site did not start"
          phase="preview"
          onRetry={d.bound ? () => void run(`/api/c/${id}/preview`, {}, "The test site is starting.") : undefined}
          retryDisabled={pending}
        />
      </Tile>

      {d.release.state !== "none" && (
        <Tile
          id="release"
          title="Release"
          to={signoff}
          action={
            projectRelease && (
              <Tip label={manage}>
                <Link
                  to={projectRelease}
                  aria-label={manage}
                  className="text-muted-foreground hover:text-foreground hover:bg-accent focus-visible:ring-ring/50 grid size-6 place-items-center rounded-md outline-none focus-visible:ring-2"
                >
                  <Rocket className="size-4" aria-hidden />
                </Link>
              </Tip>
            )
          }
        >
          <div className="space-y-1">
            <p className="flex items-center gap-2 text-sm font-medium">
              <StatusDot tone={look.tone} />
              {word}
            </p>
            {reasons.length > 0 && (
              <ul className="text-muted-foreground space-y-0.5 pl-4 text-xs">
                {reasons.slice(0, 3).map((r) => (
                  <li key={r} className="text-pretty">
                    {r}
                  </li>
                ))}
              </ul>
            )}
          </div>
          {!releaseNotYet && <ReleaseButtons d={d.releaseActions} id={id} pending={pending} run={run} size="sm" />}
        </Tile>
      )}

      {pairs.length > 0 && (
        <Tile id="screens" title="Screens" meta={`${formatNumber(pairs.length)} changed`} to={signoff}>
          <SnapshotStrip id={id} project={d.project} pairs={pairs} />
        </Tile>
      )}
    </div>
  )
}
