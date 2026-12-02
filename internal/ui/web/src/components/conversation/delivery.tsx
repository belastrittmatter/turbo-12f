import { Tip } from "@/components/optics/tooltip"
import { cn } from "@/lib/utils"

export type Delivery = "queued" | "failed"

const marks: Record<Delivery, { word: string; tip: string; dot: string; text: string }> = {
  queued: { word: "Queued", tip: "Sending when the factory is back", dot: "bg-muted-foreground/60", text: "text-muted-foreground" },
  failed: { word: "Not sent", tip: "The factory refused this message, so it is kept here and not sent again", dot: "bg-destructive", text: "text-destructive" },
}

/** A message the factory has not taken yet: a dot and one word. */
export function DeliveryMark({ delivery }: { delivery: Delivery }) {
  const m = marks[delivery]
  return (
    <>
      {" · "}
      <Tip label={m.tip}>
        <span data-mark="delivery" data-delivery={delivery} tabIndex={0} className={cn("inline-flex items-center gap-1 whitespace-nowrap", m.text)}>
          <span className={cn("size-1.5 shrink-0 rounded-full", m.dot)} aria-hidden />
          {m.word}
        </span>
      </Tip>
    </>
  )
}

/** The factory's database is unreachable: this page came from the chat alone. */
export function OfflineBanner() {
  return (
    <p role="status" data-slot="offline" className="text-muted-foreground bg-muted/40 mb-2 flex items-start gap-2 rounded-md border px-3 py-2 text-sm text-pretty">
      <span className="bg-muted-foreground/60 mt-1.5 size-1.5 shrink-0 rounded-full" aria-hidden />
      <span>The factory is unreachable. Chat still works: what you write is kept and sent when it is back. Everything else waits.</span>
    </p>
  )
}
