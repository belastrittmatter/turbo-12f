import { Archive, DotsThree, PencilSimple, PushPin, PushPinSlash, Stop, Trash, type Icon } from "@phosphor-icons/react"
import { useState } from "react"
import { Link } from "react-router"

import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/optics/dropdown-menu"
import { DeleteDialog, RenameDialog } from "@/components/shell/conversation-dialogs"
import type { SidebarConv } from "@/components/shell/sidebar-model"
import { StatusDot } from "@/components/status"
import type { ConversationActions } from "@/lib/conversation-actions"
import { useLanding } from "@/lib/landing"
import { plainTitle } from "@/lib/text"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

const focusRing = "ring-sidebar-ring outline-none focus-visible:ring-2"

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
        <Tip label="More">
          <DropdownMenuTrigger
            render={
              <button
                type="button"
                aria-label={`More actions for ${label}`}
                className={cn("text-muted-foreground hover:bg-sidebar-border hover:text-foreground grid size-7 shrink-0 place-items-center rounded-md transition-opacity data-popup-open:opacity-100", focusRing, className)}
              />
            }
          >
            <DotsThree className="size-4" weight="bold" aria-hidden />
          </DropdownMenuTrigger>
        </Tip>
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

/** A conversation in a list: it opens where its stage says (`useLanding`). The one you are in is marked and keeps its menu in view. */
export function ConversationNode({
  conv,
  project,
  current,
  pathname,
  actions,
  onNavigate,
}: {
  conv: SidebarConv
  project: string
  current: boolean
  pathname: string
  actions: ConversationActions
  onNavigate: () => void
}) {
  const label = plainTitle(conv.title)
  const landing = useLanding()
  return (
    <li className="group/conv relative">
      <Tip label={label}>
        <Link
          to={landing(conv.id)}
          onClick={onNavigate}
          aria-current={current ? "true" : undefined}
          className={cn(
            "hover:bg-sidebar-accent relative flex min-h-9 items-start gap-2.5 rounded-lg py-2 pr-9 pl-2.5 text-[0.8125rem] leading-snug transition-colors",
            focusRing,
            current && "text-foreground font-medium",
          )}
        >
          <span className={cn("mt-[0.3125rem] flex shrink-0", conv.running && "animate-pulse")}>
            <StatusDot now={conv.now} tone={conv.paused ? "neutral" : undefined} />
          </span>
          <span className="min-w-0 flex-1">
            <span className="line-clamp-2 break-words">{label}</span>
            {conv.needs && <span className="text-muted-foreground mt-0.5 block truncate text-xs font-normal">{conv.needs}</span>}
            {conv.paused && <span className="text-muted-foreground mt-0.5 block truncate text-xs font-normal">Paused</span>}
          </span>
        </Link>
      </Tip>
      {conv.pinned && !current && <PushPin className="text-muted-foreground pointer-events-none absolute top-3 right-3 size-3 group-focus-within/conv:hidden group-hover/conv:hidden" weight="fill" aria-hidden />}
      <ConversationMenu
        conv={conv}
        project={project}
        actions={actions}
        className={cn("absolute top-1.5 right-1", !current && "opacity-0 group-focus-within/conv:opacity-100 group-hover/conv:opacity-100")}
      />
    </li>
  )
}
