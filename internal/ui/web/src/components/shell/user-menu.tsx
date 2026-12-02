import { Bug, CaretUpDown, GearSix, LinkSimple, SignOut, UserCircle } from "@phosphor-icons/react"
import { useState } from "react"
import { useNavigate } from "react-router"

import { api } from "@/api/client"
import type { Session } from "@/api/types"
import { Avatar } from "@/components/avatar"
import { useFeedbackDialog } from "@/lib/feedback-dialog"
import { Badge } from "@/components/optics/badge"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/optics/dropdown-menu"
import { toast } from "@/components/optics/sonner"
import { themeIcons, themeLabels, themeOrder } from "@/components/shell/theme-options"
import { resetPeople } from "@/lib/people"
import { useApp } from "@/lib/store"
import { cn } from "@/lib/utils"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/optics/tooltip"

type SignedIn = Extract<Session, { signedIn: true }>

function useSignOut() {
  const navigate = useNavigate()
  const setSession = useApp((s) => s.setSession)
  return async () => {
    try {
      await api.post("/api/signout")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Sign out did not go through.")
      return
    }
    resetPeople()
    setSession(await api.session())
    navigate("/signin")
  }
}

export function UserMenu({ user, collapsed = false }: { user: SignedIn; collapsed?: boolean }) {
  const navigate = useNavigate()
  const signOut = useSignOut()
  const pref = useApp((s) => s.themePref)
  const setPref = useApp((s) => s.setThemePref)
  const setSession = useApp((s) => s.setSession)
  const [linkingTS, setLinkingTS] = useState(false)
  const [open, setOpen] = useState(false)
  const shownName = user.displayName?.trim() || user.email

  const linkTailscale = async () => {
    setLinkingTS(true)
    try {
      const res = await api.post<{ notice?: string }>("/api/account/tailscale")
      setSession(await api.session())
      toast.success(res.notice ?? "Tailscale account linked.")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not link Tailscale account.")
    } finally {
      setLinkingTS(false)
    }
  }

  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <Tooltip disabled={!collapsed || open}>
        <TooltipTrigger
          render={
            <DropdownMenuTrigger
              render={
                <button
                  type="button"
                  aria-label="Account menu"
                  className={cn(
                    "hover:bg-sidebar-accent focus-visible:ring-ring/50 data-popup-open:bg-sidebar-accent flex w-full items-center gap-2.5 rounded-lg p-1.5 text-left outline-none focus-visible:ring-2",
                    collapsed && "size-10 justify-center p-0",
                  )}
                >
                  <Avatar descriptor={user.avatar} label={shownName} className="size-7" />
                  {!collapsed && (
                    <>
                      <span className="min-w-0 flex-1">
                        <span className="block truncate text-sm font-medium">{shownName}</span>
                        {(user.handle || shownName !== user.email) && <span className="text-muted-foreground block truncate text-xs">{user.handle ? `@${user.handle}` : user.email}</span>}
                      </span>
                      <CaretUpDown className="text-muted-foreground size-4 shrink-0" aria-hidden />
                    </>
                  )}
                </button>
              }
            />
          }
        />
        <TooltipContent side="right">{shownName}</TooltipContent>
      </Tooltip>
      <DropdownMenuContent side={collapsed ? "right" : "top"} align={collapsed ? "end" : "start"} className="min-w-56">
        <DropdownMenuLabel>
          <span className="text-foreground block truncate text-sm">{shownName}</span>
          {(user.handle || shownName !== user.email) && (
            <span className="text-muted-foreground block truncate text-xs font-normal">{user.handle ? `@${user.handle} · ${user.email}` : user.email}</span>
          )}
          {user.operator && <Badge variant="secondary" className="mt-1">Operator</Badge>}
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        <div className="px-2 py-1.5">
          <div role="group" aria-label="Theme" className="bg-muted/60 grid grid-cols-3 rounded-lg border p-0.5">
            {themeOrder.map((key) => {
              const Glyph = themeIcons[key]
              const active = pref === key
              return (
                <button
                  key={key}
                  type="button"
                  aria-pressed={active}
                  onClick={() => setPref(key)}
                  className={cn(
                    "text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 inline-flex h-7 items-center justify-center gap-1 rounded-md px-2 text-xs font-medium outline-none transition-colors focus-visible:ring-2",
                    active && "bg-background text-foreground shadow-sm ring-1 ring-black/5 dark:ring-white/10",
                  )}
                >
                  <Glyph className="size-3.5 shrink-0" aria-hidden />
                  <span>{themeLabels[key]}</span>
                </button>
              )
            })}
          </div>
        </div>
        <DropdownMenuSeparator />
        <DropdownMenuItem onClick={() => navigate("/u/me")}>
          <UserCircle aria-hidden /> Your profile
        </DropdownMenuItem>
        <DropdownMenuItem onClick={() => navigate("/settings")}>
          <GearSix aria-hidden /> Settings
        </DropdownMenuItem>
        <DropdownMenuItem onClick={() => useFeedbackDialog.getState().show()}>
          <Bug aria-hidden /> Report a problem
        </DropdownMenuItem>
        {user.currentTailscale && (
          <DropdownMenuItem disabled={linkingTS} onClick={() => void linkTailscale()}>
            <LinkSimple aria-hidden /> Link Tailscale ({user.currentTailscale})
          </DropdownMenuItem>
        )}
        <DropdownMenuItem onClick={() => void signOut()}>
          <SignOut aria-hidden /> Sign out
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
