import { ArrowSquareOut, Globe } from "@phosphor-icons/react"
import { useEffect, useState } from "react"

import type { TrySite } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Tip } from "@/components/optics/tooltip"
import { DotWord } from "@/components/project/standing"
import { formatDuration } from "@/lib/format"

export function lifetime(minutes: number): string {
  if (minutes >= 60 && minutes % 60 === 0) return `${minutes / 60} ${minutes === 60 ? "hour" : "hours"}`
  return `${minutes} minutes`
}

function secondsLeft(site: TrySite, now: number): number {
  const at = site.expiresAt ? Date.parse(site.expiresAt) : Number.NaN
  if (Number.isNaN(at)) return site.remainingSeconds ?? 0
  return Math.max(0, Math.round((at - now) / 1000))
}

function useNow(active: boolean): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!active) return
    setNow(Date.now())
    const timer = setInterval(() => setNow(Date.now()), 30_000)
    return () => clearInterval(timer)
  }, [active])
  return now
}

export function siteHost(url: string): string {
  try {
    return new URL(url).host
  } catch {
    return url
  }
}

export function TrySiteLine({ site }: { site: TrySite }) {
  const now = useNow(site.state === "live")
  if (site.state === "none") return null
  if (site.state === "building" || site.busy) {
    return (
      <p className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-sm">
        <DotWord tone="warn" pulse>
          Publishing
        </DotWord>
        <span className="text-muted-foreground text-xs">Building and uploading takes a few minutes.</span>
      </p>
    )
  }
  if (site.state === "live" && secondsLeft(site, now) > 0 && site.url) {
    const left = secondsLeft(site, now)
    return (
      <p className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-sm">
        <DotWord tone="success">Live</DotWord>
        <span className="text-muted-foreground text-xs tabular-nums">{left < 60 ? "under a minute left" : `${formatDuration(left)} left`}</span>
        <a href={site.url} target="_blank" rel="noopener noreferrer" className="text-foreground focus-visible:ring-ring/50 inline-flex min-w-0 items-center gap-1 rounded text-xs underline underline-offset-4 outline-none focus-visible:ring-2">
          <span className="truncate">{siteHost(site.url)}</span>
          <ArrowSquareOut className="size-3 shrink-0" aria-hidden />
        </a>
      </p>
    )
  }
  if (site.state === "refused" || site.state === "failed") {
    return (
      <p className="grid gap-0.5 text-sm">
        <DotWord tone="warn">{site.state === "refused" ? "Refused" : "Failed"}</DotWord>
        {site.reason && <span className="text-muted-foreground text-xs text-pretty">{site.reason}</span>}
      </p>
    )
  }
  return <DotWord tone="neutral">Expired</DotWord>
}

export function TryOnlineButton({ site, pending, onPublish }: { site: TrySite; pending: boolean; onPublish: () => void }) {
  if (!site.canPublish) return null
  const busy = pending || site.busy || site.state === "building"
  return (
    <Tip label="Puts the latest build online on the factory's account for a short time. The factory allows only a few live sites at once, and a few publishes a day for each project.">
      <Button variant="outline" size="sm" disabled={busy} onClick={onPublish}>
        <Globe aria-hidden /> Try it online for {lifetime(site.ttlMinutes)}
      </Button>
    </Tip>
  )
}

export function TryOnline(props: { site: TrySite; pending: boolean; onPublish: () => void }) {
  return (
    <div className="grid justify-items-start gap-2">
      <TryOnlineButton {...props} />
      <TrySiteLine site={props.site} />
    </div>
  )
}
