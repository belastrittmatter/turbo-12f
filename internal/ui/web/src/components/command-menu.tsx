import { Cube, Eye, Gauge, GearSix, Monitor, Moon, NotePencil, PlugsConnected, Sun, UserCircle, UsersThree } from "@phosphor-icons/react"
import { useEffect, type ReactNode } from "react"
import { useLocation, useNavigate } from "react-router"

import type { Session } from "@/api/types"
import {
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/components/optics/command"
import { TitleTip } from "@/components/title-tip"
import { ensureFreshHome } from "@/lib/home"
import { requestPath, requestShortcuts, sectionPath } from "@/lib/request-tabs"
import { plainTitle } from "@/lib/text"
import { useApp } from "@/lib/store"

type SignedIn = Extract<Session, { signedIn: true }>

export function CommandMenu({ user }: { user: SignedIn }) {
  const open = useApp((s) => s.commandOpen)
  const setOpen = useApp((s) => s.setCommandOpen)
  const home = useApp((s) => s.home)
  const seen = useApp((s) => s.seen)
  const setTheme = useApp((s) => s.setThemePref)
  const navigate = useNavigate()
  const { pathname, search } = useLocation()
  const detailed = new URLSearchParams(search).get("view") === "detailed"
  const current = /^\/(?:c|r)\/([^/]+)/.exec(pathname)?.[1]

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key.toLowerCase() === "k" && (e.metaKey || e.ctrlKey)) {
        e.preventDefault()
        useApp.getState().setCommandOpen(!useApp.getState().commandOpen)
      }
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [])

  useEffect(() => {
    if (!open) return
    const ctl = new AbortController()
    void ensureFreshHome(ctl.signal).catch(() => undefined)
    return () => ctl.abort()
  }, [open])

  const go = (to: string) => {
    setOpen(false)
    navigate(to)
  }
  const pick = (action: () => void) => {
    setOpen(false)
    action()
  }

  return (
    <CommandDialog open={open} onOpenChange={setOpen} title="Search" description="Jump to a conversation, a tab or a page">
      <CommandInput placeholder="Search conversations, tabs and pages…" />
      <CommandList>
        <CommandEmpty>Nothing matches.</CommandEmpty>
        <CommandGroup heading="Pages">
          <Item icon={<NotePencil />} onSelect={() => go("/")} value="New Conversation Conversations home">
            New Conversation
          </Item>
          <Item icon={<Eye />} onSelect={() => go("/observer")} value="Observer activity approvals scope">
            Observer
          </Item>
          <Item icon={<GearSix />} onSelect={() => go("/settings")} value="Settings account security password tailscale">
            Settings
          </Item>
          <Item icon={<UserCircle />} onSelect={() => go("/observer?tab=profile")} value="Observer profile preferences">
            Observer profile
          </Item>
          {user.operator && (
            <>
              <Item icon={<Gauge />} onSelect={() => go("/usage")} value="Usage Scorecard tokens cost runs">
                Usage
              </Item>
              <Item icon={<PlugsConnected />} onSelect={() => go("/connections")} value="Connections GitHub agy omp Claude Code OAuth API key">
                Connections
              </Item>
              <Item icon={<UsersThree />} onSelect={() => go("/access")} value="People and teams access">
                People and teams
              </Item>
            </>
          )}
        </CommandGroup>
        {current && (
          <CommandGroup heading={`This conversation: ${current}`}>
            {requestShortcuts
              .filter((t) => !t.operatorOnly || user.operator)
              .map((t) => (
                <Item
                  key={`${t.slug}-${t.section ?? ""}-${t.label}`}
                  icon={<t.icon />}
                  value={`${t.label} of this conversation`}
                  onSelect={() => go(t.section ? sectionPath(current, t.slug, t.section, detailed) : requestPath(current, t.slug, detailed || t.detailed === true))}
                >
                  {t.label}
                </Item>
              ))}
          </CommandGroup>
        )}
        {home && home.requests.length > 0 && (
          <CommandGroup heading="Conversations">
            {home.requests.slice(0, 30).map((r) => (
              <CommandItem key={r.id} value={`${plainTitle(r.title)} ${r.id} ${r.product}`} onSelect={() => go(`/c/${r.id}`)}>
                <TitleTip shown={r.title} full={r.fullTitle} focusable={false} className="min-w-0 flex-1 truncate">
                  {plainTitle(r.title)}
                </TitleTip>
                <span className="text-muted-foreground font-mono text-[0.6875rem]">{r.id}</span>
              </CommandItem>
            ))}
          </CommandGroup>
        )}
        {seen.length > 0 && (
          <CommandGroup heading="Products">
            {seen.map((p) => (
              <Item key={p} icon={<Cube />} value={`${p} product`} onSelect={() => go(`/p/${encodeURIComponent(p)}`)}>
                {p}
              </Item>
            ))}
          </CommandGroup>
        )}
        <CommandGroup heading="Theme">
          <Item icon={<Sun />} value="Light theme" onSelect={() => pick(() => setTheme("light"))}>
            Light
          </Item>
          <Item icon={<Moon />} value="Dark theme" onSelect={() => pick(() => setTheme("dark"))}>
            Dark
          </Item>
          <Item icon={<Monitor />} value="System theme" onSelect={() => pick(() => setTheme("system"))}>
            System
          </Item>
        </CommandGroup>
      </CommandList>
    </CommandDialog>
  )
}

function Item({ icon, value, onSelect, children }: { icon: ReactNode; value: string; onSelect: () => void; children: ReactNode }) {
  return (
    <CommandItem value={value} onSelect={onSelect}>
      {icon}
      {children}
    </CommandItem>
  )
}
