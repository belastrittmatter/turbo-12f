import { formatStamp, formatStampFull, formatTook } from "@/lib/format"

/**
 * One quiet line after the factory's name: when it replied and how long it took ("10:42 · took 1m 12s").
 * `ts` is Unix seconds (0 when unknown); `took` is whole seconds (absent or 0 when unknown). Each part is left out when unknown.
 */
export function ReplyStamp({ ts, took }: { ts: number; took?: number }) {
  const hasTime = ts > 0
  const hasTook = took !== undefined && took > 0
  if (!hasTime && !hasTook) return null
  return (
    <span className="text-muted-foreground tabular-nums">
      {hasTime && (
        <>
          {" · "}
          <time className="whitespace-nowrap" dateTime={new Date(ts * 1000).toISOString()} title={formatStampFull(ts)}>
            {formatStamp(ts)}
          </time>
        </>
      )}
      {hasTook && <span data-slot="reply-took" className="whitespace-nowrap">{` · took ${formatTook(took)}`}</span>}
    </span>
  )
}
