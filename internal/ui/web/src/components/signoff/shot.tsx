import { ImageBroken } from "@phosphor-icons/react"
import { useEffect, useState, type ReactEventHandler } from "react"

import { cn } from "@/lib/utils"

/** Why a screenshot could not be shown, in words a person can act on. */
async function whyMissing(src: string, signal: AbortSignal): Promise<string> {
  try {
    const res = await fetch(src, { method: "HEAD", credentials: "same-origin", signal })
    if (res.status === 404) return "The run did not save this screenshot."
    if (res.status === 401 || res.status === 403) return "You do not have access to this screenshot."
    if (res.ok) return "The saved file is not a readable image."
    return "The factory could not send it."
  } catch {
    return "The connection failed."
  }
}

export type ShotState = {
  src: string
  failed: boolean
  reason: string
  size: { w: number; h: number } | null
  /** Spread on the `<img>` that shows `src`. */
  imgProps: { src: string; onLoad: ReactEventHandler<HTMLImageElement>; onError: () => void }
}

/**
 * One screenshot's load: its natural size once it has loaded, and, when it fails, the reason. The reason is looked up
 * once the browser gave up, so a screenshot that loads never costs a second request.
 */
export function useShot(src: string): ShotState {
  const [loaded, setLoaded] = useState<{ src: string; w: number; h: number } | null>(null)
  const [failed, setFailed] = useState<{ src: string; reason: string } | null>(null)
  const broken = failed?.src === src

  useEffect(() => {
    if (!failed || failed.src !== src || failed.reason !== "") return
    const ctl = new AbortController()
    void whyMissing(src, ctl.signal).then((reason) => {
      if (!ctl.signal.aborted) setFailed({ src, reason })
    })
    return () => ctl.abort()
  }, [failed, src])

  return {
    src,
    failed: broken,
    reason: broken ? failed.reason : "",
    size: loaded?.src === src ? { w: loaded.w, h: loaded.h } : null,
    imgProps: {
      src,
      onLoad: (e) => setLoaded({ src, w: e.currentTarget.naturalWidth, h: e.currentTarget.naturalHeight }),
      onError: () => setFailed({ src, reason: "" }),
    },
  }
}

/** Stands in for a screenshot that cannot be shown. It fills its frame, so a card keeps its size. */
export function ShotMissing({ reason, alt, compact, className }: { reason: string; alt: string; compact?: boolean; className?: string }) {
  return (
    <div role="img" aria-label={`${alt}: screenshot not available${reason ? `. ${reason}` : ""}`} className={cn("text-muted-foreground bg-muted grid size-full place-items-center p-3 text-center", className)}>
      <div className="flex max-w-[16rem] flex-col items-center gap-1.5">
        <ImageBroken className={compact ? "size-5" : "size-7"} aria-hidden />
        <p className={cn("text-foreground font-medium", compact ? "text-[0.6875rem]" : "text-xs")}>Screenshot not available</p>
        {reason && <p className={cn("text-pretty", compact ? "text-[0.625rem] leading-snug" : "text-xs")}>{reason}</p>}
      </div>
    </div>
  )
}

/** A screenshot that fills its frame, or the stand-in when it cannot load. */
export function ShotImage({ src, alt, className, compact }: { src: string; alt: string; className?: string; compact?: boolean }) {
  const shot = useShot(src)
  if (shot.failed) return <ShotMissing reason={shot.reason} alt={alt} compact={compact} />
  return <img {...shot.imgProps} alt={alt} loading="lazy" className={cn("size-full object-contain", className)} />
}
