import type { ReactNode } from "react"

import { cn } from "@/lib/utils"

/** "5 minutes ago", "3 days ago": a past moment in words a person would say. */
export function agoInWords(ts: number, now = Date.now() / 1000): string {
  const seconds = Math.max(0, now - ts)
  const unit = (n: number, word: string) => `${n} ${word}${n === 1 ? "" : "s"} ago`
  if (seconds < 60) return "just now"
  if (seconds < 3600) return unit(Math.floor(seconds / 60), "minute")
  if (seconds < 86400) return unit(Math.floor(seconds / 3600), "hour")
  if (seconds < 86400 * 30) return unit(Math.floor(seconds / 86400), "day")
  return `on ${new Date(ts * 1000).toLocaleDateString("en-GB", { day: "numeric", month: "short", year: "numeric" })}`
}

/**
 * One person in a list. The hairline and the kerb edge match `Row` in evidence/frame.tsx; this row wraps its action under the
 * name on a phone and leaves room for an avatar that is larger than a status icon.
 */
export function PersonRow({ avatar, edge, trailing, children }: { avatar: ReactNode; edge?: boolean; trailing?: ReactNode; children: ReactNode }) {
  return (
    <li className="relative flex flex-wrap items-center gap-x-3 gap-y-2 py-3 pr-4 pl-5">
      {edge && <span aria-hidden className="kerb absolute inset-y-0 left-0 w-1" />}
      {avatar}
      <div className="min-w-0 flex-1 basis-52">{children}</div>
      {trailing && <div className={cn("flex shrink-0 flex-wrap items-center gap-2")}>{trailing}</div>}
    </li>
  )
}
