import {
  ArrowRight,
  ArrowsClockwise,
  Bell,
  Bug,
  Checks,
  EnvelopeOpen,
  EnvelopeSimple,
  HandPalm,
  Trash,
  UserPlus,
  X,
} from "@phosphor-icons/react"
import { useState } from "react"
import { Link } from "react-router"

import { api } from "@/api/client"
import type { NotificationItem } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from "@/components/optics/popover"
import { toast } from "@/components/optics/sonner"
import { fetchHome } from "@/lib/home"
import { useApp } from "@/lib/store"
import { plainTitle } from "@/lib/text"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

const needsAction = (item: NotificationItem) => item.kind !== "testing" && item.kind !== "team-invite-accepted"

type Filter = "all" | "unread" | "needs" | "testing"
type Action = "read" | "unread" | "remove" | "read-all" | "clear-all"

export function NotificationMenu() {
  const home = useApp((s) => s.home)
  const updateHomeNotifications = useApp((s) => s.updateHomeNotifications)
  const [open, setOpen] = useState(false)
  const [filter, setFilter] = useState<Filter>("all")
  const [refreshing, setRefreshing] = useState(false)
  const [busy, setBusy] = useState(false)

  const items: NotificationItem[] = home?.notifications ?? [
    ...(home?.inbox ?? []).map((i) => ({
      id: `inbox:${i.request}:${i.what}`,
      kind: "needs" as const,
      request: i.request,
      title: i.title,
      what: i.what,
      read: false,
    })),
    ...(home?.testing ?? []).map((id) => ({
      id: `testing:${id}`,
      kind: "testing" as const,
      request: id,
      title: id,
      what: "Bug bash invitation",
      read: false,
    })),
  ]

  const total = items.length
  const unreadCount = items.filter((i) => !i.read).length
  const needsCount = items.filter(needsAction).length
  const testingCount = items.filter((i) => i.kind === "testing").length
  const clearable = items.filter((item) => item.kind !== "team-invite")

  const activeFilter: Filter =
    filter === "needs" && needsCount === 0
      ? "all"
      : filter === "testing" && testingCount === 0
        ? "all"
        : filter

  const urgency = (i: NotificationItem) => (needsAction(i) ? 0 : 2) + (i.read ? 1 : 0)
  const filtered = items
    .filter((i) => {
      if (activeFilter === "unread") return !i.read
      if (activeFilter === "needs") return needsAction(i)
      if (activeFilter === "testing") return i.kind === "testing"
      return true
    })
    .sort((a, b) => urgency(a) - urgency(b))

  const refresh = async () => {
    setRefreshing(true)
    try {
      await fetchHome()
    } catch {
    } finally {
      setRefreshing(false)
    }
  }

  const handleOpenChange = (next: boolean) => {
    setOpen(next)
    if (next) void refresh()
  }

  const mutate = async (action: Action, ids: string[]) => {
    const prev = items
    const idSet = new Set(ids)
    updateHomeNotifications((cur) => {
      switch (action) {
        case "read":
        case "read-all":
          return cur.map((it) => (idSet.has(it.id) ? { ...it, read: true } : it))
        case "unread":
          return cur.map((it) => (idSet.has(it.id) ? { ...it, read: false } : it))
        case "remove":
        case "clear-all":
          return cur.filter((it) => !idSet.has(it.id))
      }
    })
    setBusy(true)
    try {
      const form: Record<string, string | string[]> = { action }
      if (ids.length === 1 && ids[0]) {
        form.id = ids[0]
      } else if (ids.length > 0) {
        form.ids = ids
      }
      await api.post("/api/notifications/state", form)
    } catch (err) {
      updateHomeNotifications(() => prev)
      toast.error(err instanceof Error ? err.message : "Could not update notification.")
    } finally {
      setBusy(false)
    }
  }

  const respond = async (team: string, invite: string, notification: string, action: "accept" | "decline") => {
    setBusy(true)
    try {
      await api.post(`/api/t/${encodeURIComponent(team)}/invites/respond`, { invite, action })
      toast.success(action === "accept" ? "Invitation accepted." : "Invitation declined.")
      await refresh()
      updateHomeNotifications((cur) => cur.filter((it) => it.id !== notification))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not respond to the invitation.")
      await refresh()
    } finally {
      setBusy(false)
    }
  }

  const tabs = [
    { value: "all" as const, label: "All", count: total },
    { value: "unread" as const, label: "Unread", count: unreadCount },
    ...(needsCount > 0 && testingCount > 0
      ? [
          { value: "needs" as const, label: "Needs you", count: needsCount },
          { value: "testing" as const, label: "Bug bash", count: testingCount },
        ]
      : []),
  ]

  return (
    <Popover open={open} onOpenChange={handleOpenChange}>
      <Tip label={unreadCount > 0 ? `${unreadCount} unread notification${unreadCount === 1 ? "" : "s"}` : "Notifications"}>
        <PopoverTrigger
          render={
            <Button
              type="button"
              variant="outline"
              size="icon-sm"
              aria-label={unreadCount > 0 ? `Notifications (${unreadCount} unread)` : total > 0 ? `Notifications (${total})` : "Notifications"}
              className={cn(
                "relative h-8 w-8 rounded-lg",
                unreadCount > 0 && "border-warning/40 text-warning hover:text-warning dark:hover:text-warning",
              )}
            />
          }
        >
          <Bell className="size-4" weight={unreadCount > 0 ? "fill" : "regular"} aria-hidden />
          {unreadCount > 0 && (
            <span
              aria-hidden
              data-slot="notification-unread-badge"
              className="absolute -top-1 -right-1 grid h-4 min-w-4 place-items-center rounded-full bg-warning px-1 text-[0.625rem] leading-none font-semibold text-background tabular-nums shadow-xs"
            >
              {unreadCount > 99 ? "99+" : unreadCount}
            </span>
          )}
        </PopoverTrigger>
      </Tip>
      <PopoverContent align="end" sideOffset={8} className="w-80 gap-0 p-0 sm:w-[26rem]">
        <div className="flex items-center justify-between gap-2 border-b px-3.5 py-2.5">
          <PopoverTitle className="text-sm font-semibold">Notifications</PopoverTitle>
          <div className="flex items-center gap-1">
            {unreadCount > 0 && (
              <Tip label="Mark all as read">
                <Button
                  type="button"
                  variant="ghost"
                  size="xs"
                  disabled={busy}
                  onClick={() => void mutate("read-all", items.filter((i) => !i.read).map((i) => i.id))}
                >
                  <Checks className="size-3.5" aria-hidden />
                  <span className="hidden sm:inline">Mark all read</span>
                </Button>
              </Tip>
            )}
            {clearable.length > 0 && (
              <Tip label="Clear all notifications">
                <Button
                  type="button"
                  variant="ghost"
                  size="xs"
                  disabled={busy}
                  onClick={() => void mutate("clear-all", clearable.map((i) => i.id))}
                  aria-label="Clear all notifications"
                >
                  <Trash className="size-3.5" aria-hidden />
                  <span className="hidden sm:inline">Clear</span>
                </Button>
              </Tip>
            )}
            <Tip label="Refresh notifications">
              <Button
                type="button"
                variant="ghost"
                size="icon-xs"
                aria-label="Refresh notifications"
                aria-busy={refreshing}
                disabled={refreshing}
                onClick={() => void refresh()}
              >
                <ArrowsClockwise className={cn("size-3.5", refreshing && "motion-safe:animate-spin")} aria-hidden />
              </Button>
            </Tip>
          </div>
        </div>

        {total > 0 && (
          <div role="tablist" aria-label="Filter notifications" className="flex flex-wrap items-center gap-1 border-b px-3 py-2">
            {tabs.map((tab) => (
              <button
                key={tab.value}
                type="button"
                role="tab"
                aria-selected={activeFilter === tab.value}
                onClick={() => setFilter(tab.value)}
                className={cn(
                  "rounded-md px-2 py-1 text-xs font-medium transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring/50",
                  activeFilter === tab.value ? "bg-accent text-foreground" : "text-muted-foreground hover:text-foreground",
                )}
              >
                {tab.label} ({tab.count})
              </button>
            ))}
          </div>
        )}

        <div className="max-h-96 overflow-y-auto">
          {total === 0 ? (
            <p className="text-muted-foreground px-4 py-8 text-center text-sm">Nothing is waiting for you.</p>
          ) : filtered.length === 0 ? (
            <p className="text-muted-foreground px-4 py-8 text-center text-sm">No {activeFilter} notifications.</p>
          ) : (
            <ul className="divide-y">
              {filtered.map((item) => {
                const { team, invite } = item
                if (item.kind === "team-invite" && team && invite) {
                  return (
                    <li key={item.id} className="relative grid gap-2 px-4 py-3">
                      <span aria-hidden className="kerb absolute inset-y-0 left-0 w-1" />
                      <div className="flex min-w-0 items-start gap-3">
                        <UserPlus className="text-warning mt-0.5 size-4 shrink-0" aria-hidden />
                        <div className="min-w-0">
                          <p className="text-sm font-semibold text-pretty wrap-anywhere">{item.title}</p>
                          <p className="text-muted-foreground text-xs wrap-anywhere">{item.what}</p>
                        </div>
                      </div>
                      <div className="flex flex-wrap gap-2 pl-7">
                        <Button type="button" size="sm" disabled={busy} onClick={() => void respond(team, invite, item.id, "accept")}>Accept</Button>
                        <Button type="button" variant="outline" size="sm" disabled={busy} onClick={() => void respond(team, invite, item.id, "decline")}>Decline</Button>
                      </div>
                    </li>
                  )
                }
                const isTesting = item.kind === "testing"
                const isTeam = item.kind === "access" || item.kind === "team-invite-accepted"
                const href = isTeam ? (team ? `/t/${encodeURIComponent(team)}/people` : "") : isTesting ? `/c/${item.request}/bugbash` : `/c/${item.request}/signoff`
                const heading = isTeam ? item.title : isTesting ? `Help test ${item.request}` : item.what
                const subtitle = isTeam
                  ? item.what
                  : isTesting
                    ? item.title && item.title !== item.request
                      ? `${plainTitle(item.title)}, bug bash`
                      : "Bug bash invitation"
                    : plainTitle(item.title)
                const row = (
                  <>
                    {isTeam ? (
                      <UserPlus className={cn("size-4 shrink-0", needsAction(item) ? "text-warning" : "text-muted-foreground")} aria-hidden />
                    ) : isTesting ? (
                      <Bug className="text-muted-foreground size-4 shrink-0" aria-hidden />
                    ) : (
                      <HandPalm className="text-warning size-4 shrink-0" weight="fill" aria-hidden />
                    )}
                    <div className="min-w-0 flex-1">
                      <p className={cn("line-clamp-2 text-sm text-pretty", item.read ? "text-muted-foreground font-normal" : "font-semibold")}>
                        {!item.read && <span aria-label="Unread" role="img" className="bg-warning mr-1.5 inline-block size-1.5 rounded-full align-middle" />}
                        {heading}
                      </p>
                      <p className="text-muted-foreground truncate text-xs">{subtitle}</p>
                    </div>
                  </>
                )
                const rowClass = "flex min-w-0 flex-1 items-center gap-3 py-2.5 pr-1 pl-4"
                return (
                  <li key={item.id} className="group hover:bg-accent/40 focus-within:bg-accent/40 relative flex items-center gap-1 pr-2 transition-colors">
                    {needsAction(item) && <span aria-hidden className="kerb absolute inset-y-0 left-0 w-1" />}
                    {href ? (
                      <Link
                        to={href}
                        onClick={() => {
                          if (!item.read) void mutate("read", [item.id])
                          setOpen(false)
                        }}
                        className={cn("focus-visible:ring-ring/50 outline-none focus-visible:ring-2 focus-visible:ring-inset", rowClass)}
                      >
                        {row}
                        <span className="text-foreground inline-flex shrink-0 items-center gap-1 text-xs font-medium">
                          Open
                          <ArrowRight className="size-3" aria-hidden />
                        </span>
                      </Link>
                    ) : <div className={rowClass}>{row}</div>}
                    <div className="flex shrink-0 items-center gap-0.5 [@media(hover:hover)]:opacity-0 [@media(hover:hover)]:group-focus-within:opacity-100 [@media(hover:hover)]:group-hover:opacity-100">
                      <Tip label={item.read ? "Mark as unread" : "Mark as read"}>
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon-xs"
                          disabled={busy}
                          aria-label={item.read ? `Mark ${heading} as unread` : `Mark ${heading} as read`}
                          onClick={() => void mutate(item.read ? "unread" : "read", [item.id])}
                        >
                          {item.read ? (
                            <EnvelopeSimple className="size-3.5" aria-hidden />
                          ) : (
                            <EnvelopeOpen className="size-3.5" aria-hidden />
                          )}
                        </Button>
                      </Tip>
                      <Tip label="Remove notification">
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon-xs"
                          disabled={busy}
                          aria-label={`Remove ${heading} notification`}
                          onClick={() => void mutate("remove", [item.id])}
                        >
                          <X className="size-3.5" aria-hidden />
                        </Button>
                      </Tip>
                    </div>
                  </li>
                )
              })}
            </ul>
          )}
        </div>
      </PopoverContent>
    </Popover>
  )
}
