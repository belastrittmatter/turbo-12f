import { Link } from "react-router"

import { ApiError } from "@/api/client"
import type { Capability } from "@/api/types"
import { useApp } from "@/lib/store"
import { cn } from "@/lib/utils"

const allowed: Capability = { allowed: true }

export function useCan(): { startConversation: Capability; createProject: Capability } {
  const can = useApp((s) => (s.session?.signedIn ? s.session.can : undefined))
  return { startConversation: can?.startConversation ?? allowed, createProject: can?.createProject ?? allowed }
}

export const GITHUB_NOT_CONNECTED = "GitHub is not connected"

export function isGitHubNotConnected(err: unknown): boolean {
  return err instanceof ApiError && err.status === 409
}

export function ConnectGate({ reason, action, className, onNavigate }: { reason: string; action: string; className?: string; onNavigate?: () => void }) {
  return (
    <div role="status" className={cn("text-muted-foreground flex flex-wrap items-center gap-x-2 gap-y-1 text-sm", className)}>
      <span className="inline-flex items-center gap-1.5 text-pretty">
        <span className="bg-warning size-1.5 shrink-0 rounded-full" aria-hidden />
        {reason}
      </span>
      <Link to="/connections" onClick={onNavigate} className="text-foreground focus-visible:ring-ring/50 rounded-sm font-medium underline underline-offset-4 outline-none focus-visible:ring-2">
        {action}
      </Link>
    </div>
  )
}
