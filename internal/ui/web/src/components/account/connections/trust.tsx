import { ArrowSquareOut, LockKey } from "@phosphor-icons/react"

import { cn } from "@/lib/utils"

/** The security page for connections. It lives in the repository's docs, next to the code that does what it says. */
export const securityDocsUrl = "https://github.com/huyle-gradion/turbo-12f/blob/main/docs/connections-security.md"

const notes: { title: string; body: string }[] = [
  { title: "What we keep", body: "Only what you add here: a key or a sign-in file. Never your provider password, and nothing else from your accounts." },
  { title: "How it is stored", body: "Sealed with AES-256-GCM before it is saved. The key that unseals it is not in the database. It is never shown again, not even to you, and never written to a log." },
  { title: "Who can use it", body: "Only runs you start. Your teammates' runs use their own connections. Whoever operates this factory's server could in principle unseal it, so give it a key with a spending limit." },
  { title: "Least privilege", body: "Use a key made just for this factory, so you can limit it and delete it without touching anything else. GitHub reaches only the repositories where you installed the app." },
  { title: "Take it back", body: "Disconnect stops the next run from using it, at once. To stop a run already going, also delete the key at the provider." },
  { title: "See it working", body: "Each connection shows when a run last used it. Test connection asks the provider if it still works, without running anything." },
]

/**
 * What happens to a credential, in plain words. `compact` is the form shown where a person is about to paste one: one
 * line that says the essential, and the rest a click away.
 */
export function TrustNotes({ compact = false, className }: { compact?: boolean; className?: string }) {
  const body = (
    <>
      <dl className={cn("grid gap-x-8 gap-y-3 text-sm", compact ? "mt-3" : "mt-3 md:grid-cols-2")}>
        {notes.map((n) => (
          <div key={n.title}>
            <dt className="font-medium">{n.title}</dt>
            <dd className="text-muted-foreground mt-0.5 text-pretty">{n.body}</dd>
          </div>
        ))}
      </dl>
      <a href={securityDocsUrl} target="_blank" rel="noopener noreferrer" className="text-foreground mt-3 inline-flex items-center gap-1 text-xs font-medium underline underline-offset-4">
        Read how connections are secured <ArrowSquareOut className="size-3.5" aria-hidden />
      </a>
    </>
  )
  if (compact) {
    return (
      <details className={cn("bg-muted/40 group rounded-xl border p-3", className)}>
        <summary className="focus-visible:ring-ring/50 flex cursor-pointer list-none items-start gap-2 rounded-md text-sm outline-none focus-visible:ring-2">
          <LockKey className="mt-0.5 size-4 shrink-0" weight="fill" aria-hidden />
          <span>
            <span className="font-semibold">How your credentials are protected</span>
            <span className="text-muted-foreground block text-xs text-pretty">Sealed before they are saved, used only for runs you start, gone the moment you disconnect. Tap for the details.</span>
          </span>
        </summary>
        {body}
      </details>
    )
  }
  return (
    <section aria-label="How your credentials are protected" className={cn("bg-muted/40 rounded-xl border p-4", className)}>
      <h3 className="flex items-center gap-1.5 text-sm font-semibold">
        <LockKey className="size-4" weight="fill" aria-hidden /> How your credentials are protected
      </h3>
      {body}
    </section>
  )
}
