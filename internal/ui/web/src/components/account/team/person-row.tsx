import type { ReactNode } from "react"

export function agoInWords(ts: number, now = Date.now() / 1000): string {
  const seconds = Math.max(0, now - ts)
  const unit = (n: number, word: string) => `${n} ${word}${n === 1 ? "" : "s"} ago`
  if (seconds < 60) return "just now"
  if (seconds < 3600) return unit(Math.floor(seconds / 60), "minute")
  if (seconds < 86400) return unit(Math.floor(seconds / 3600), "hour")
  if (seconds < 86400 * 30) return unit(Math.floor(seconds / 86400), "day")
  return `on ${new Date(ts * 1000).toLocaleDateString("en-GB", { day: "numeric", month: "short", year: "numeric" })}`
}

export function PersonRow({ avatar, edge, trailing, children }: { avatar: ReactNode; edge?: boolean; trailing?: ReactNode; children: ReactNode }) {
  return (
    <li className="relative flex items-start gap-3 py-3 pr-4 pl-5 @2xl/main:items-center">
      {edge && <span aria-hidden className="kerb absolute inset-y-0 left-0 w-1" />}
      {avatar}
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-2">
        <div className="min-w-0 flex-1 basis-48">{children}</div>
        {trailing && <div className="flex shrink-0 flex-wrap items-center gap-2">{trailing}</div>}
      </div>
    </li>
  )
}
