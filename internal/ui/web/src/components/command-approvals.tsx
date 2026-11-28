import { Check, Prohibit, TerminalWindow } from "@phosphor-icons/react"
import { useId, useState, type FormEvent } from "react"
import { Link } from "react-router"

import { decideCommand } from "@/api/observer"
import type { Approval, CommandDecision } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { formatAgoAt } from "@/lib/format"
import { requestPath, type TabSlug } from "@/lib/request-tabs"
import { useApp } from "@/lib/store"
import { plainTitle } from "@/lib/text"
import { cn } from "@/lib/utils"

const decidedText: Record<CommandDecision, (reason: string) => string> = {
  allow: () => "Approved. The command runs now.",
  deny: (reason) => (reason ? "Denied. The agent gets your reason." : "Denied. The agent does not run it."),
}

export function RequestLink({ id, tab = "", className }: { id: string; tab?: TabSlug; className?: string }) {
  const known = useApp((s) => s.home?.requests.find((r) => r.id === id))
  const title = known ? plainTitle(known.title) : id
  return (
    <Link to={requestPath(id, tab)} title={known?.fullTitle ?? id} className={cn("text-foreground font-medium underline-offset-4 hover:underline", className)}>
      {title}
    </Link>
  )
}

function CommandRow({ approval: a, showRequest }: { approval: Approval; showRequest: boolean }) {
  const [denying, setDenying] = useState(false)
  const [reason, setReason] = useState("")
  const [busy, setBusy] = useState(false)
  const reasonId = useId()

  const decide = async (decision: CommandDecision) => {
    const why = decision === "deny" ? reason.trim() : ""
    setBusy(true)
    try {
      await decideCommand(a.id, decision, why)
      toast.success(decidedText[decision](why))
      setDenying(false)
      setReason("")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "The decision did not go through.")
    } finally {
      setBusy(false)
    }
  }

  const deny = (e: FormEvent) => {
    e.preventDefault()
    void decide("deny")
  }

  return (
    <li className="grid gap-2">
      <pre className="bg-muted/60 max-h-36 overflow-auto rounded-md border px-2.5 py-2 font-mono text-xs leading-relaxed break-all whitespace-pre-wrap">
        <code>{a.command}</code>
      </pre>
      <p className="text-muted-foreground flex flex-wrap items-center gap-x-1 text-xs">
        <TerminalWindow className="size-3.5 shrink-0" aria-hidden />
        <span className="text-foreground">{a.role || "An agent"}</span>
        <span>wants to run this</span>
        {a.lane && <span>for part {a.lane}</span>}
        {showRequest && (
          <>
            <span>in</span>
            <RequestLink id={a.request} className="max-w-48 truncate" />
          </>
        )}
        <span>{formatAgoAt(a.asked_at)}</span>
      </p>
      {a.cwd && (
        <p title={a.cwd} className="text-muted-foreground truncate font-mono text-[0.6875rem]">
          {a.cwd}
        </p>
      )}
      {!a.canDecide ? (
        <p className="text-muted-foreground text-xs">The person who opened the conversation or an Operator can approve it.</p>
      ) : denying ? (
        <form onSubmit={deny} className="grid gap-2">
          <Label htmlFor={reasonId} className="text-xs">
            Reason the agent sees (optional)
          </Label>
          <Input id={reasonId} value={reason} onChange={(e) => setReason(e.target.value)} autoComplete="off" autoFocus className="h-8" />
          <div className="flex items-center gap-2">
            <Button type="submit" size="sm" variant="destructive" disabled={busy}>
              <Prohibit aria-hidden /> Deny
            </Button>
            <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={() => setDenying(false)}>
              Cancel
            </Button>
          </div>
        </form>
      ) : (
        <div className="flex items-center gap-2">
          <Button size="sm" disabled={busy} onClick={() => void decide("allow")}>
            <Check aria-hidden /> Approve
          </Button>
          <Button size="sm" variant="outline" disabled={busy} onClick={() => setDenying(true)}>
            <Prohibit aria-hidden /> Deny
          </Button>
        </div>
      )}
    </li>
  )
}

export function CommandApprovals({ items, showRequest = false, className }: { items: Approval[]; showRequest?: boolean; className?: string }) {
  return (
    <ul className={cn("grid gap-4 divide-y [&>li]:pt-4 [&>li:first-child]:pt-0", className)}>
      {items.map((a) => (
        <CommandRow key={a.id} approval={a} showRequest={showRequest} />
      ))}
    </ul>
  )
}
