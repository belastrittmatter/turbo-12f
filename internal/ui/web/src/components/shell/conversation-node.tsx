import { Archive, CaretRight, DotsThree, PencilSimple, PushPin, PushPinSlash, Stop, Trash, type Icon } from "@phosphor-icons/react"
import { useEffect, useRef, useState } from "react"
import { Link } from "react-router"

import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/optics/dropdown-menu"
import { DeleteDialog, RenameDialog } from "@/components/shell/conversation-dialogs"
import { NeedsCount, RowEdge } from "@/components/shell/marks"
import type { SidebarConv } from "@/components/shell/sidebar-model"
import { StatusDot } from "@/components/status"
import type { ConversationActions } from "@/lib/conversation-actions"
import { chatLink, conversationPath, evidenceLink, evidenceLinks, overviewLink, settingsLink, settingsLinks, signoffLink, type ConversationLink } from "@/lib/request-tabs"
import { plainTitle } from "@/lib/text"
import { cn } from "@/lib/utils"

const focusRing = "ring-sidebar-ring outline-none focus-visible:ring-2"

export function PageRow({
  to,
  link,
  active,
  caret = false,
  needs = 0,
  onNavigate,
}: {
  to: string
  link: ConversationLink
  active: boolean
  caret?: boolean
  needs?: number
  onNavigate: () => void
}) {
  const ref = useRef<HTMLAnchorElement>(null)
  useEffect(() => {
    if (active) ref.current?.scrollIntoView?.({ block: "nearest" })
  }, [active])
  return (
    <li>
      <Link
        ref={ref}
        to={to}
        aria-current={active ? "page" : undefined}
        onClick={onNavigate}
        className={cn(
          "text-muted-foreground hover:bg-sidebar-accent hover:text-foreground relative flex min-h-8 items-center gap-2.5 rounded-lg px-2.5 py-1 text-[0.8125rem] transition-colors",
          focusRing,
          active && "bg-sidebar-accent text-foreground font-medium",
        )}
      >
        <RowEdge active={active} needs={false} />
        <link.icon className="size-4 shrink-0" weight={active ? "fill" : "regular"} aria-hidden />
        <span className="min-w-0 flex-1 truncate">{link.label}</span>
        {needs > 0 && <NeedsCount count={needs} label="waiting on you" />}
        {caret && <CaretRight className={cn("size-3.5 shrink-0 transition-transform", active && "rotate-90")} aria-hidden />}
      </Link>
    </li>
  )
}

/** The pages of one conversation: the place you are at, so it lists only for the conversation you are in. */
function ConversationPages({ id, pathname, signoffNeeds, onNavigate }: { id: string; pathname: string; signoffNeeds: number; onNavigate: () => void }) {
  const at = (l: ConversationLink) => conversationPath(id, l.path)
  const within = (prefix: string) => pathname === `/c/${id}/${prefix}` || pathname.startsWith(`/c/${id}/${prefix}/`)
  const here = (l: ConversationLink) => (l.path === "" ? pathname === `/c/${id}` : pathname === at(l) || pathname.startsWith(`${at(l)}/`))
  const evidenceOpen = within("evidence")
  const settingsOpen = within("settings")

  const children = (links: ConversationLink[]) => (
    <ul className="mt-px mb-0.5 ml-3 flex flex-col gap-px">
      {links.map((l) => (
        <PageRow key={l.path} to={at(l)} link={l} active={here(l)} onNavigate={onNavigate} />
      ))}
    </ul>
  )

  return (
    <ul aria-label="Conversation pages" className="mt-0.5 mb-1.5 ml-3 flex flex-col gap-px">
      <PageRow to={at(overviewLink)} link={overviewLink} active={here(overviewLink)} onNavigate={onNavigate} />
      <PageRow to={at(chatLink)} link={chatLink} active={here(chatLink)} onNavigate={onNavigate} />
      <PageRow to={at(evidenceLink)} link={evidenceLink} active={evidenceOpen} caret onNavigate={onNavigate} />
      {evidenceOpen && <li>{children(evidenceLinks)}</li>}
      <PageRow to={at(signoffLink)} link={signoffLink} active={here(signoffLink)} needs={signoffNeeds} onNavigate={onNavigate} />
      <PageRow to={at(settingsLink)} link={settingsLink} active={settingsOpen} caret onNavigate={onNavigate} />
      {settingsOpen && <li>{children(settingsLinks)}</li>}
    </ul>
  )
}

function RowAction({ icon: Glyph, label, onSelect, destructive = false }: { icon: Icon; label: string; onSelect: () => void; destructive?: boolean }) {
  return (
    <DropdownMenuItem variant={destructive ? "destructive" : undefined} onClick={onSelect}>
      <Glyph aria-hidden /> {label}
    </DropdownMenuItem>
  )
}

/** What can be done to a conversation: rename, pin, stop or archive, delete. `className` places the trigger. */
export function ConversationMenu({ conv, project, actions, className }: { conv: SidebarConv; project: string; actions: ConversationActions; className?: string }) {
  const [dialog, setDialog] = useState<"rename" | "delete" | null>(null)
  const [busy, setBusy] = useState(false)
  const label = plainTitle(conv.title)
  const act = async (fn: () => Promise<boolean>) => {
    setBusy(true)
    try {
      await fn()
    } finally {
      setBusy(false)
    }
  }
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <button
              type="button"
              aria-label={`More actions for ${label}`}
              title="More"
              className={cn("text-muted-foreground hover:bg-sidebar-border hover:text-foreground grid size-7 shrink-0 place-items-center rounded-md transition-opacity data-popup-open:opacity-100", focusRing, className)}
            />
          }
        >
          <DotsThree className="size-4" weight="bold" aria-hidden />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-auto min-w-44">
          <RowAction icon={PencilSimple} label="Rename" onSelect={() => setDialog("rename")} />
          <RowAction icon={conv.pinned ? PushPinSlash : PushPin} label={conv.pinned ? "Unpin" : "Pin"} onSelect={() => void act(() => actions.pin(conv.id, !conv.pinned))} />
          {conv.running ? (
            <RowAction icon={Stop} label="Stop the factory" onSelect={() => void act(() => actions.stop(conv.id))} />
          ) : (
            <RowAction icon={Archive} label="Archive" onSelect={() => void act(() => actions.archive(conv.id, true, project))} />
          )}
          <DropdownMenuSeparator />
          <RowAction icon={Trash} label="Delete" destructive onSelect={() => setDialog("delete")} />
        </DropdownMenuContent>
      </DropdownMenu>
      {busy && <span className="sr-only" role="status">Working</span>}
      {dialog === "rename" && <RenameDialog id={conv.id} title={conv.title} onClose={() => setDialog(null)} actions={actions} />}
      {dialog === "delete" && <DeleteDialog id={conv.id} title={conv.title} project={project} onClose={() => setDialog(null)} actions={actions} />}
    </>
  )
}

/** A conversation in the list. The one you are in opens its pages under it, and keeps its menu in view. */
export function ConversationNode({
  conv,
  project,
  current,
  pathname,
  actions,
  onNavigate,
  menu = true,
}: {
  conv: SidebarConv
  project: string
  current: boolean
  pathname: string
  actions: ConversationActions
  onNavigate: () => void
  /** False when the menu already sits in the title row above, as in a draft project's panel. */
  menu?: boolean
}) {
  const label = plainTitle(conv.title)
  return (
    <li className="group/conv relative">
      <Link
        to={`/c/${conv.id}`}
        title={label}
        onClick={onNavigate}
        aria-current={pathname === `/c/${conv.id}` ? "page" : undefined}
        className={cn(
          "hover:bg-sidebar-accent relative flex min-h-9 items-start gap-2.5 rounded-lg py-2 pr-9 pl-2.5 text-[0.8125rem] leading-snug transition-colors",
          focusRing,
          current && "text-foreground font-medium",
        )}
      >
        <span className={cn("mt-[0.3125rem] flex shrink-0", conv.running && "animate-pulse")}>
          <StatusDot now={conv.now} />
        </span>
        <span className="min-w-0 flex-1">
          <span className="line-clamp-2 break-words">{label}</span>
          {conv.needs && <span className="text-muted-foreground mt-0.5 block truncate text-xs font-normal">{conv.needs}</span>}
        </span>
      </Link>
      {conv.pinned && !current && menu && <PushPin className="text-muted-foreground pointer-events-none absolute top-3 right-3 size-3 group-focus-within/conv:hidden group-hover/conv:hidden" weight="fill" aria-hidden />}
      {menu && (
        <ConversationMenu
          conv={conv}
          project={project}
          actions={actions}
          className={cn("absolute top-1.5 right-1", !current && "opacity-0 group-focus-within/conv:opacity-100 group-hover/conv:opacity-100")}
        />
      )}
      {current && <ConversationPages id={conv.id} pathname={pathname} signoffNeeds={conv.needs ? 1 : 0} onNavigate={onNavigate} />}
    </li>
  )
}
