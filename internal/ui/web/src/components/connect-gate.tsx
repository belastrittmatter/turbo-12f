import { PlugsConnected } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { Capability } from "@/api/types"
import { Button } from "@/components/optics/button"
import { useApp } from "@/lib/store"
import { cn } from "@/lib/utils"

const allowed: Capability = { allowed: true }

/**
 * What the signed-in person may start. The server decides (by what they connected, and whether they run the
 * factory) and says so in the session; a session without the answer allows everything, and the server still refuses.
 */
export function useCan(): { startConversation: Capability; createProject: Capability } {
  const can = useApp((s) => (s.session?.signedIn ? s.session.can : undefined))
  return { startConversation: can?.startConversation ?? allowed, createProject: can?.createProject ?? allowed }
}

/** The reason an action is off, with the one button that turns it on: Your connections. */
export function ConnectGate({ reason, action, className }: { reason: string; action: string; className?: string }) {
  return (
    <div role="status" className={cn("text-muted-foreground flex flex-wrap items-center gap-x-3 gap-y-1.5 text-sm", className)}>
      <span className="inline-flex items-center gap-1.5 text-pretty">
        <PlugsConnected className="size-4 shrink-0" aria-hidden /> {reason}
      </span>
      <Button render={<Link to="/connections" />} nativeButton={false} variant="outline" size="sm">
        {action}
      </Button>
    </div>
  )
}
