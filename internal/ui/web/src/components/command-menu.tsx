import { Bug, ChatCircleDots, Eye, FolderSimple, Gauge, GearSix, Monitor, Moon, NotePencil, PlugsConnected, SquaresFour, Sun } from "@phosphor-icons/react"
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
import { useFeedbackDialog } from "@/lib/feedback-dialog"
import { useLanding } from "@/lib/landing"
import { parseNavPath } from "@/lib/nav-context"
import { conversationLinks, conversationPath, projectLinks, projectPath } from "@/lib/request-tabs"
import { plainTitle } from "@/lib/text"
import { useApp } from "@/lib/store"
import { useTeamScope } from "@/lib/team-scope"

type SignedIn = Extract<Session, { signedIn: true }>

function isTyping(target: EventTarget | null): boolean {
  return target instanceof HTMLElement && (target.isContentEditable || /^(?:INPUT|TEXTAREA|SELECT)$/.test(target.tagName) || target.getAttribute("role") === "textbox")
}

function modalOpen(): boolean {
  return document.querySelector('[role="dialog"],[role="alertdialog"],[role="menu"],[aria-modal="true"]') !== null
}

export function CommandMenu({ user }: { user: SignedIn }) {
  const open = useApp((s) => s.commandOpen)
  const setOpen = useApp((s) => s.setCommandOpen)
  const home = useApp((s) => s.home)
  const seen = useApp((s) => s.seen)
  const landing = useLanding()
  const { current } = useTeamScope()
  const setTheme = useApp((s) => s.setThemePref)
  const navigate = useNavigate()
  const { pathname, search } = useLocation()
  const detailed = new URLSearchParams(search).get("view") === "detailed"
  const here = parseNavPath(pathname)

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const key = e.key.toLowerCase()
      const { commandOpen, setCommandOpen } = useApp.getState()
      const free = !isTyping(e.target) && !modalOpen()
      if (key === "k" && (e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey) {
        if (!commandOpen && !free) return
        e.preventDefault()
        setCommandOpen(!commandOpen)
        return
      }
      if (key === "f" && !e.metaKey && !e.ctrlKey && !e.altKey && !e.shiftKey && !e.repeat && !e.defaultPrevented && free) {
        e.preventDefault()
        setCommandOpen(true)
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
  const conversations = [...(home?.requests ?? []), ...(home?.archivedRequests ?? [])]
    .filter((r) => r.project !== "" || r.draftTeam === current?.slug)
  const archivedIds = new Set((home?.archivedRequests ?? []).map((r) => r.id))

  return (
    <CommandDialog open={open} onOpenChange={setOpen} title="Search" description="Jump to a project, a conversation or a page">
      <CommandInput placeholder="Search projects and conversations…" />
      <CommandList>
        <CommandEmpty>Nothing matches. Try a project or conversation name.</CommandEmpty>
        {here.kind === "conversation" && (
          <CommandGroup heading="This conversation">
            {conversationLinks.map((t) => (
              <Item key={t.path} icon={<t.icon />} value={`${t.label} of this conversation`} onSelect={() => go(conversationPath(here.id, t.path, detailed))}>
                {t.label}
              </Item>
            ))}
          </CommandGroup>
        )}
        {here.kind === "project" && (
          <CommandGroup heading="This project">
            {projectLinks.map((t) => (
              <Item key={t.path} icon={<t.icon />} value={`${t.label} of this project`} onSelect={() => go(projectPath(here.project, t.path))}>
                {t.label}
              </Item>
            ))}
          </CommandGroup>
        )}
        {seen.length > 0 && (
          <CommandGroup heading="Projects">
            {seen.map((p) => (
              <Item key={p} icon={<FolderSimple />} value={`${p} project`} onSelect={() => go(projectPath(p))}>
                {p}
              </Item>
            ))}
          </CommandGroup>
        )}
        {conversations.length > 0 && (
          <CommandGroup heading="Conversations">
            {conversations.slice(0, 200).map((r) => (
              <CommandItem key={r.id} value={`${plainTitle(r.title)} ${r.id} ${r.project}`} onSelect={() => go(landing(r.id))} className={itemClass}>
                <TitleTip shown={r.title} full={r.fullTitle} focusable={false} className="min-w-0 flex-1 truncate">
                  {plainTitle(r.title)}
                </TitleTip>
                {archivedIds.has(r.id) && <span className="text-muted-foreground text-[0.6875rem]">archived</span>}
                {r.project && <span className="text-muted-foreground font-mono text-[0.6875rem]">{r.project}</span>}
              </CommandItem>
            ))}
          </CommandGroup>
        )}
        <CommandGroup heading="Pages">
          <Item icon={<NotePencil />} onSelect={() => go("/")} value="New conversation New project home">
            New conversation
          </Item>
          <Item icon={<SquaresFour />} onSelect={() => go("/projects")} value="All projects overview needs you in progress finished">
            All projects
          </Item>
          <Item icon={<Eye />} onSelect={() => go("/observer")} value="Observer activity approvals scope profile preferences learned">
            Observer
          </Item>
          <Item icon={<GearSix />} onSelect={() => go("/settings")} value="Settings account security password tailscale">
            Settings
          </Item>
          {user.operator && (
            <Item icon={<Gauge />} onSelect={() => go("/usage")} value="Usage Scorecard tokens cost runs">
              Usage
            </Item>
          )}
          {user.operator && (
            <Item icon={<ChatCircleDots />} onSelect={() => go("/feedback")} value="Feedback reports problems triage">
              Feedback
            </Item>
          )}
          <Item icon={<PlugsConnected />} onSelect={() => go("/connections")} value="Connections GitHub agy omp OAuth API key credentials">
            Connections
          </Item>
          <Item icon={<Bug />} onSelect={() => pick(() => useFeedbackDialog.getState().show())} value="Report a problem feedback bug something went wrong">
            Report a problem
          </Item>
        </CommandGroup>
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
      <p aria-hidden className="text-muted-foreground flex items-center gap-4 border-t px-4 py-2 text-xs">
        <span>
          <Key>↑</Key> <Key>↓</Key> to move
        </span>
        <span>
          <Key>Enter</Key> to open
        </span>
        <span>
          <Key>Esc</Key> to close
        </span>
      </p>
    </CommandDialog>
  )
}

function Item({ icon, value, onSelect, children }: { icon: ReactNode; value: string; onSelect: () => void; children: ReactNode }) {
  return (
    <CommandItem value={value} onSelect={onSelect} className={itemClass}>
      {icon}
      {children}
    </CommandItem>
  )
}

const itemClass = "before:bg-primary relative before:absolute before:inset-y-1.5 before:left-0 before:w-0.5 before:rounded-full before:opacity-0 data-[selected=true]:before:opacity-100"

function Key({ children }: { children: ReactNode }) {
  return <kbd className="bg-muted text-foreground rounded border px-1 py-px font-mono text-[0.6875rem]">{children}</kbd>
}
