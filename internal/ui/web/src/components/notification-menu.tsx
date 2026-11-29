import {
  ArrowRight,
  ArrowsClockwise,
  Bell,
  Bug,
  Checks,
  EnvelopeOpen,
  EnvelopeSimple,
  Trash,
  X,
} from "@phosphor-icons/react"
import { useState } from "react"
import { Link } from "react-router"

import { api } from "@/api/client"
import type { NotificationItem } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from "@/components/optics/popover"
import { toast } from "@/components/optics/sonner"
import { fetchHome } from "@/lib/home"
import { useApp } from "@/lib/store"
import { plainTitle } from "@/lib/text"
import { cn } from "@/lib/utils"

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
  const needsCount = items.filter((i) => i.kind === "needs").length
  const testingCount = items.filter((i) => i.kind === "testing").length

  const activeFilter: Filter =
    filter === "needs" && needsCount === 0
      ? "all"
      : filter === "testing" && testingCount === 0
        ? "all"
        : filter

  const filtered = items.filter((i) => {
    if (activeFilter === "unread") return !i.read
    if (activeFilter === "needs") return i.kind === "needs"
    if (activeFilter === "testing") return i.kind === "testing"
    return true
  })

  const refresh = async () => {
    setRefreshing(true)
    try {
      await fetchHome()
    } catch {
      // Keep cached notifications if background refresh fails.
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
      <PopoverTrigger
        render={
          <Button
            type="button"
            variant="outline"
            size="icon-sm"
            aria-label={unreadCount > 0 ? `Notifications (${unreadCount} unread)` : total > 0 ? `Notifications (${total})` : "Notifications"}
            title={unreadCount > 0 ? `${unreadCount} unread notification${unreadCount === 1 ? "" : "s"}` : "Notifications"}
            className={cn(
              "relative h-8 w-8 rounded-lg",
              unreadCount > 0 && "border-amber-500/40 text-amber-700 hover:text-amber-800 dark:text-amber-300 dark:hover:text-amber-200",
            )}
          />
        }
      >
        <Bell className="size-4" weight={unreadCount > 0 ? "fill" : "regular"} aria-hidden />
        {unreadCount > 0 && (
          <span
            aria-hidden
            data-slot="notification-unread-badge"
            className="absolute -top-1 -right-1 grid h-4 min-w-4 place-items-center rounded-full bg-amber-500 px-1 text-[0.625rem] leading-none font-semibold text-white tabular-nums shadow-xs"
          >
            {unreadCount > 99 ? "99+" : unreadCount}
          </span>
        )}
      </PopoverTrigger>
      <PopoverContent align="end" sideOffset={8} className="w-80 gap-0 p-0 sm:w-[26rem]">
        <div className="flex items-center justify-between gap-2 border-b px-3.5 py-2.5">
          <PopoverTitle className="flex items-center gap-2 text-sm font-medium">
            Notifications
            {unreadCount > 0 && (
              <Badge variant="secondary" className="tabular-nums">
                {unreadCount} unread
              </Badge>
            )}
          </PopoverTitle>
          <div className="flex items-center gap-1">
            {unreadCount > 0 && (
              <Button
                type="button"
                variant="ghost"
                size="xs"
                disabled={busy}
                onClick={() => void mutate("read-all", items.filter((i) => !i.read).map((i) => i.id))}
                title="Mark all as read"
              >
                <Checks className="size-3.5" aria-hidden />
                <span className="hidden sm:inline">Mark all read</span>
              </Button>
            )}
            {total > 0 && (
              <Button
                type="button"
                variant="ghost"
                size="xs"
                disabled={busy}
                onClick={() => void mutate("clear-all", items.map((i) => i.id))}
                aria-label="Clear all notifications"
                title="Clear all notifications"
              >
                <Trash className="size-3.5" aria-hidden />
                <span className="hidden sm:inline">Clear</span>
              </Button>
            )}
            <Button
              type="button"
              variant="ghost"
              size="icon-xs"
              aria-label="Refresh notifications"
              title="Refresh notifications"
              disabled={refreshing}
              onClick={() => void refresh()}
            >
              <ArrowsClockwise className={cn("size-3.5", refreshing && "animate-spin")} aria-hidden />
            </Button>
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

        <div className="max-h-96 overflow-y-auto p-2">
          {total === 0 ? (
            <p className="text-muted-foreground py-8 text-center text-sm">Nothing is waiting for you.</p>
          ) : filtered.length === 0 ? (
            <p className="text-muted-foreground py-8 text-center text-sm">No {activeFilter} notifications.</p>
          ) : (
            <ul className="space-y-1">
              {filtered.map((item) => {
                const isTesting = item.kind === "testing"
                const href = isTesting ? `/c/${item.request}/bugbash` : `/c/${item.request}/signoff`
                const heading = isTesting ? `Help test ${item.request}` : item.what
                const subtitle = isTesting
                  ? item.title && item.title !== item.request
                    ? `${plainTitle(item.title)} · Bug bash`
                    : "Bug bash invitation"
                  : plainTitle(item.title)
                return (
                  <li
                    key={item.id}
                    className={cn(
                      "group flex items-center gap-1 rounded-lg pr-1 transition-colors",
                      item.read ? "hover:bg-muted/50 opacity-75" : "bg-amber-500/[0.06] hover:bg-amber-500/10",
                    )}
                  >
                    <Link
                      to={href}
                      onClick={() => {
                        if (!item.read) void mutate("read", [item.id])
                        setOpen(false)
                      }}
                      className="focus-visible:ring-ring/50 flex min-w-0 flex-1 items-center gap-3 rounded-lg px-2.5 py-2 outline-none focus-visible:ring-2"
                    >
                      <span
                        className={cn(
                          "relative grid size-8 shrink-0 place-items-center rounded-full",
                          isTesting
                            ? "bg-muted text-muted-foreground"
                            : "bg-amber-500/15 text-amber-700 dark:text-amber-300",
                        )}
                      >
                        {isTesting ? (
                          <Bug className="size-4" aria-hidden />
                        ) : (
                          <Bell className="size-4" weight={item.read ? "regular" : "fill"} aria-hidden />
                        )}
                        {!item.read && (
                          <span
                            aria-label="Unread"
                            className="ring-background absolute -top-0.5 -right-0.5 size-2.5 rounded-full bg-amber-500 ring-2"
                          />
                        )}
                      </span>
                      <div className="min-w-0 flex-1">
                        <p className={cn("truncate text-sm", item.read ? "font-normal" : "font-semibold")}>{heading}</p>
                        <p className="text-muted-foreground truncate text-xs">{subtitle}</p>
                      </div>
                      <ArrowRight className="text-muted-foreground size-3.5 shrink-0 opacity-60 group-hover:opacity-100" aria-hidden />
                    </Link>
                    <div className="flex shrink-0 items-center gap-0.5">
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-xs"
                        disabled={busy}
                        aria-label={item.read ? `Mark ${heading} as unread` : `Mark ${heading} as read`}
                        title={item.read ? "Mark as unread" : "Mark as read"}
                        onClick={() => void mutate(item.read ? "unread" : "read", [item.id])}
                      >
                        {item.read ? (
                          <EnvelopeSimple className="size-3.5" aria-hidden />
                        ) : (
                          <EnvelopeOpen className="size-3.5" aria-hidden />
                        )}
                      </Button>
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-xs"
                        disabled={busy}
                        aria-label={`Remove ${heading} notification`}
                        title="Remove notification"
                        onClick={() => void mutate("remove", [item.id])}
                      >
                        <X className="size-3.5" aria-hidden />
                      </Button>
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
