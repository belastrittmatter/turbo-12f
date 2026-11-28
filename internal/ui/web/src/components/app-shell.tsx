import {
  Archive,
  ArrowCounterClockwise,
  ArrowsInLineVertical,
  CaretRight,
  CaretUpDown,
  Eye,
  FolderPlus,
  Gauge,
  GearSix,
  Key,
  LinkSimple,
  MagnifyingGlass,
  Monitor,
  Moon,
  NotePencil,
  PlugsConnected,
  Plus,
  SidebarSimple,
  SignOut,
  Sun,
  UserCircle,
  UsersThree,
  X,
  type Icon,
} from "@phosphor-icons/react"
import { Suspense, createContext, useContext, useEffect, useMemo, useState, type FormEvent, type ReactNode } from "react"
import { createPortal } from "react-dom"
import { Link, Outlet, useLocation, useNavigate } from "react-router"

import { api } from "@/api/client"
import type { Session } from "@/api/types"
import { TitleTip } from "@/components/title-tip"
import { Brand } from "@/components/brand"
import { CommandMenu } from "@/components/command-menu"
import { ConnectProductDialog } from "@/components/connect-product-dialog"
import { ErrorBoundary } from "@/components/error-boundary"
import { Badge } from "@/components/optics/badge"
import { Breadcrumb, BreadcrumbItem, BreadcrumbLink, BreadcrumbList, BreadcrumbPage, BreadcrumbSeparator } from "@/components/optics/breadcrumb"
import { Button } from "@/components/optics/button"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/optics/dropdown-menu"
import { toast, Toaster } from "@/components/optics/sonner"
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarInset,
  SidebarMenu,
  SidebarMenuAction,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSub,
  SidebarMenuSubButton,
  SidebarMenuSubItem,
  SidebarProvider,
  SidebarRail,
  SidebarTrigger,
  useSidebar,
} from "@/components/optics/sidebar"
import { useApprovals, useObserver } from "@/api/observer"
import { NotificationMenu } from "@/components/notification-menu"
import { ObserverBubble } from "@/components/observer-bubble"
import { PageSkeleton } from "@/components/page"
import { StatusDot } from "@/components/status"
import { fetchHome } from "@/lib/home"
import { ProductSync, refreshProducts } from "@/lib/products"
import { requestTabs } from "@/lib/request-tabs"
import { useApp } from "@/lib/store"
import { plainTitle } from "@/lib/text"
import type { ThemePref } from "@/lib/theme"
import { cn } from "@/lib/utils"

type SignedIn = Extract<Session, { signedIn: true }>

const shortcut = /Mac|iPhone|iPad/.test(navigator.platform) ? "⌘K" : "Ctrl K"
const themeLabels: Record<ThemePref, string> = { system: "System", light: "Light", dark: "Dark" }
const themeIcons: Record<ThemePref, Icon> = { system: Monitor, light: Sun, dark: Moon }
const themeOrder: ThemePref[] = ["light", "dark", "system"]

const rail =
  "group-data-[collapsible=icon]:size-10! group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:gap-0 group-data-[collapsible=icon]:p-0! group-data-[collapsible=icon]:data-active:bg-sidebar-primary group-data-[collapsible=icon]:data-active:text-sidebar-primary-foreground"
const railIcon = "size-[18px] shrink-0 group-data-[collapsible=icon]:size-5"
const railLabel = "truncate group-data-[collapsible=icon]:hidden"

const SlotContext = createContext<HTMLElement | null>(null)

export function TopBarActions({ children }: { children: ReactNode }) {
  const slot = useContext(SlotContext)
  return slot ? createPortal(children, slot) : null
}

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
    setSession(await api.session())
    navigate("/signin")
  }
}

export function ThemeSwitch({ className }: { className?: string }) {
  const pref = useApp((s) => s.themePref)
  const setPref = useApp((s) => s.setThemePref)
  return (
    <div role="group" aria-label="Theme" className={cn("bg-muted/60 inline-flex rounded-lg border p-0.5", className)}>
      {themeOrder.map((key) => {
        const Glyph = themeIcons[key]
        return (
          <button
            key={key}
            type="button"
            aria-pressed={pref === key}
            aria-label={themeLabels[key]}
            title={themeLabels[key]}
            onClick={() => setPref(key)}
            className={cn(
              "text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 grid h-7 w-8 place-items-center rounded-md outline-none transition-colors focus-visible:ring-2",
              pref === key && "bg-background text-foreground shadow-sm ring-1 ring-black/5 dark:ring-white/10",
            )}
          >
            <Glyph className="size-4" aria-hidden />
          </button>
        )
      })}
    </div>
  )
}

function PasswordDialog({ user, open, onOpenChange }: { user: SignedIn; open: boolean; onOpenChange: (open: boolean) => void }) {
  const setSession = useApp((s) => s.setSession)
  const [current, setCurrent] = useState("")
  const [password, setPassword] = useState("")
  const [confirm, setConfirm] = useState("")
  const [error, setError] = useState("")
  const [working, setWorking] = useState(false)

  const handleOpenChange = (next: boolean) => {
    onOpenChange(next)
    if (!next) {
      setCurrent("")
      setPassword("")
      setConfirm("")
      setError("")
    }
  }

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (password !== confirm) {
      setError("The two passwords do not match.")
      return
    }
    setWorking(true)
    setError("")
    try {
      const form: Record<string, string> = { password }
      if (user.hasPassword) form.current = current
      await api.post("/api/account/password", form)
      setSession(await api.session())
      toast.success(user.hasPassword ? "Password updated." : "Password set.")
      handleOpenChange(false)
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not save the password.")
    } finally {
      setWorking(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogPopup containerClassName="gap-5 pb-0">
        <form onSubmit={(e) => void submit(e)} className="grid gap-4">
          <DialogHeader>
            <DialogTitle>{user.hasPassword ? "Change password" : "Set a password"}</DialogTitle>
            <DialogDescription>
              {user.hasPassword ? "Use this password when signing in with your email." : "Add a password so you can sign in with your email anytime."}
            </DialogDescription>
          </DialogHeader>
          {error && <p role="alert" className="text-danger text-sm">{error}</p>}
          {user.hasPassword && (
            <div className="grid gap-1.5">
              <Label htmlFor="own-current-pw">Current password</Label>
              <Input id="own-current-pw" type="password" value={current} onChange={(e) => setCurrent(e.target.value)} required autoComplete="current-password" />
            </div>
          )}
          <div className="grid gap-1.5">
            <Label htmlFor="own-new-pw">New password (8+ characters)</Label>
            <Input id="own-new-pw" type="password" value={password} onChange={(e) => setPassword(e.target.value)} required minLength={8} autoComplete="new-password" />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="own-confirm-pw">Confirm new password</Label>
            <Input id="own-confirm-pw" type="password" value={confirm} onChange={(e) => setConfirm(e.target.value)} required minLength={8} autoComplete="new-password" />
          </div>
          <DialogFooter>
            <DialogClose render={<Button type="button" variant="outline" />}>Cancel</DialogClose>
            <Button type="submit" disabled={working}>Save password</Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  )
}

function UserMenu({ user }: { user: SignedIn }) {
  const navigate = useNavigate()
  const signOut = useSignOut()
  const pref = useApp((s) => s.themePref)
  const setPref = useApp((s) => s.setThemePref)
  const setSession = useApp((s) => s.setSession)
  const [pwOpen, setPwOpen] = useState(false)
  const [linkingTS, setLinkingTS] = useState(false)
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
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <SidebarMenuButton size="lg" tooltip={shownName} aria-label="Account menu" className={cn("data-open:bg-sidebar-accent", rail)}>
              <span className="bg-primary text-primary-foreground grid size-8 shrink-0 place-items-center rounded-full text-xs font-semibold uppercase">{shownName.slice(0, 1)}</span>
              <span className="grid min-w-0 flex-1 text-left leading-tight group-data-[collapsible=icon]:hidden">
                <span className="truncate text-sm font-medium">{shownName}</span>
                <span className="text-muted-foreground truncate text-xs">{user.operator ? "Operator" : "Member"}</span>
              </span>
              <CaretUpDown className="text-muted-foreground size-4 shrink-0 group-data-[collapsible=icon]:hidden" aria-hidden />
            </SidebarMenuButton>
          }
        />
        <DropdownMenuContent align="end" side="top" className="min-w-56">
          <DropdownMenuLabel>
            <span className="text-foreground block truncate text-sm">{shownName}</span>
            {shownName !== user.email && <span className="text-muted-foreground block truncate text-xs font-normal">{user.email}</span>}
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
          <DropdownMenuItem onClick={() => navigate("/settings")}>
            <GearSix aria-hidden /> Settings
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => navigate("/profile")}>
            <UserCircle aria-hidden /> Observer profile
          </DropdownMenuItem>
          {user.operator && (
            <DropdownMenuItem onClick={() => navigate("/connections")}>
              <PlugsConnected aria-hidden /> Connections
            </DropdownMenuItem>
          )}
          <DropdownMenuItem onClick={() => setPwOpen(true)}>
            <Key aria-hidden /> {user.hasPassword ? "Change password" : "Set password"}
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
      <PasswordDialog user={user} open={pwOpen} onOpenChange={setPwOpen} />
    </>
  )
}

function useHomeIndex() {
  const hasHome = useApp((s) => s.home !== null)
  useEffect(() => {
    if (hasHome) return
    const ctl = new AbortController()
    void fetchHome(ctl.signal).catch(() => undefined)
    return () => ctl.abort()
  }, [hasHome])
}

function RailGroupLabel({ children }: { children: ReactNode }) {
  return <SidebarGroupLabel className="group-data-[collapsible=icon]:hidden">{children}</SidebarGroupLabel>
}

function RailDivider() {
  return <div aria-hidden className="bg-sidebar-border mx-3 my-1 hidden h-px group-data-[collapsible=icon]:block" />
}

function decodeSegment(segment: string): string {
  try {
    return decodeURIComponent(segment)
  } catch {
    return segment
  }
}

function productRoute(pathname: string): { product: string; preferences: boolean } | null {
  const m = /^\/p\/([^/]+)(\/(?:preferences|settings))?(?:\/|$)/.exec(pathname)
  if (!m?.[1]) return null
  return { product: decodeSegment(m[1]), preferences: Boolean(m[2]) }
}

function AppSidebar({ user }: { user: SignedIn }) {
  const { pathname } = useLocation()
  const navigate = useNavigate()
  const { state, setOpenMobile, isMobile, toggleSidebar } = useSidebar()
  useHomeIndex()
  const products = useApp((s) => s.seen)
  const home = useApp((s) => s.home)
  const heads = useApp((s) => s.heads)
  const setCommandOpen = useApp((s) => s.setCommandOpen)
  const observer = useObserver()
  const approvals = useApprovals()
  const [connectOpen, setConnectOpen] = useState(false)
  const [openProducts, setOpenProducts] = useState<Record<string, boolean>>({})
  const [prevConvProduct, setPrevConvProduct] = useState<string | null>(null)
  const [prevActiveProduct, setPrevActiveProduct] = useState<string | null>(null)
  const [sidebarQuery, setSidebarQuery] = useState("")
  const [archivedOpen, setArchivedOpen] = useState(false)
  const [restoring, setRestoring] = useState<string | null>(null)
  const collapsed = state === "collapsed" && !isMobile

  const activeProduct = productRoute(pathname)?.product ?? null
  const convMatch = /^\/(?:c|r)\/([^/]+)/.exec(pathname)
  const activeConvId = convMatch?.[1] ? decodeSegment(convMatch[1]) : null
  const activeConvProduct =
    (activeConvId ? heads[activeConvId]?.product : undefined) ||
    home?.requests.find((r) => r.id === activeConvId)?.product ||
    null

  if (activeConvProduct !== prevConvProduct) {
    setPrevConvProduct(activeConvProduct)
    if (activeConvProduct && !openProducts[activeConvProduct]) {
      setOpenProducts((prev) => ({ ...prev, [activeConvProduct]: true }))
    }
  }

  if (activeProduct !== prevActiveProduct) {
    setPrevActiveProduct(activeProduct)
    if (activeProduct && !openProducts[activeProduct]) {
      setOpenProducts((prev) => ({ ...prev, [activeProduct]: true }))
    }
  }

  const conversationsByProduct = useMemo(() => {
    const map = new Map<string, { id: string; title: string; now: string; updated: number }[]>()
    for (const r of home?.requests ?? []) {
      if (!r.product) continue
      const list = map.get(r.product) ?? []
      list.push({ id: r.id, title: r.title, now: r.now, updated: r.updated })
      map.set(r.product, list)
    }
    for (const list of map.values()) {
      list.sort((a, b) => b.updated - a.updated)
    }
    if (activeConvId && activeConvProduct) {
      const list = map.get(activeConvProduct) ?? []
      if (!list.some((c) => c.id === activeConvId)) {
        const head = heads[activeConvId]
        map.set(activeConvProduct, [
          { id: activeConvId, title: head?.title || activeConvId, now: head?.now || "", updated: Number.MAX_SAFE_INTEGER },
          ...list,
        ])
      }
    }
    return map
  }, [home?.requests, activeConvId, activeConvProduct, heads])

  const query = sidebarQuery.trim().toLowerCase()
  const filteredProducts = useMemo(() => {
    if (!query) {
      return products.map((p) => ({
        name: p,
        convs: conversationsByProduct.get(p) ?? [],
      }))
    }
    return products
      .map((p) => {
        const allConvs = conversationsByProduct.get(p) ?? []
        const productMatch = p.toLowerCase().includes(query)
        const matchingConvs = allConvs.filter(
          (c) => plainTitle(c.title).toLowerCase().includes(query) || c.id.toLowerCase().includes(query),
        )
        if (!productMatch && matchingConvs.length === 0) return null
        return {
          name: p,
          convs: matchingConvs.length > 0 ? matchingConvs : allConvs,
        }
      })
      .filter((item): item is { name: string; convs: { id: string; title: string; now: string; updated: number }[] } => item !== null)
  }, [products, conversationsByProduct, query])

  const rawArchived = home?.archivedProducts
  const archivedProducts = useMemo(
    () => (user.operator ? (rawArchived ?? []) : []),
    [user.operator, rawArchived],
  )
  const filteredArchived = useMemo(() => {
    if (!query) return archivedProducts
    return archivedProducts.filter(
      (a) => a.name.toLowerCase().includes(query) || (a.repository ?? "").toLowerCase().includes(query),
    )
  }, [archivedProducts, query])

  const restoreArchived = async (name: string) => {
    setRestoring(name)
    try {
      const res = await api.post<{ notice?: string }>(`/api/p/${encodeURIComponent(name)}/archive`, { archived: "0" })
      await Promise.all([fetchHome().catch(() => undefined), refreshProducts()])
      toast.success(res.notice ?? `Restored ${name}.`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : `Could not restore ${name}.`)
    } finally {
      setRestoring(null)
    }
  }

  const hasOpenProducts = Object.values(openProducts).some(Boolean)
  const showProducts = products.length > 0 || archivedProducts.length > 0 || user.operator
  const observerPending = approvals.data?.pending?.length ?? 0
  const observerStatus = observer.data?.status ?? "off"

  const items: { to: string; label: string; icon: Icon; active: boolean; badge?: number; liveStatus?: string }[] = [
    { to: "/", label: "New Conversation", icon: NotePencil, active: pathname === "/" },
    { to: "/observer", label: "Observer", icon: Eye, active: pathname.startsWith("/observer"), badge: observerPending, liveStatus: observerStatus },
  ]
  if (user.operator) {
    items.push(
      { to: "/scorecard", label: "Scorecard", icon: Gauge, active: pathname.startsWith("/scorecard") },
      { to: "/connections", label: "Connections", icon: PlugsConnected, active: pathname.startsWith("/connections") },
      { to: "/access", label: "People and teams", icon: UsersThree, active: pathname.startsWith("/access") },
    )
  }

  return (
    <>
      <Sidebar collapsible="icon" aria-label="Main">
        <SidebarHeader className="gap-1 p-2">
          <div className={cn("flex h-10 items-center", collapsed ? "justify-center" : "justify-between pr-1 pl-2")}>
            <Brand compact={collapsed} />
            {!collapsed && !isMobile && (
              <button
                type="button"
                aria-label="Collapse sidebar"
                title="Collapse sidebar (Ctrl+B)"
                onClick={toggleSidebar}
                className="text-muted-foreground hover:bg-sidebar-accent hover:text-foreground focus-visible:ring-ring/50 grid size-8 place-items-center rounded-lg outline-none focus-visible:ring-2"
              >
                <SidebarSimple className="size-[18px]" aria-hidden />
              </button>
            )}
          </div>
          {collapsed ? (
            <SidebarMenu>
              <SidebarMenuItem>
                <SidebarMenuButton tooltip="Expand sidebar" aria-label="Expand sidebar" onClick={toggleSidebar} className={rail}>
                  <SidebarSimple className={railIcon} aria-hidden />
                </SidebarMenuButton>
              </SidebarMenuItem>
              <SidebarMenuItem>
                <SidebarMenuButton tooltip={`Search (${shortcut})`} aria-label="Search sidebar" onClick={() => setCommandOpen(true)} className={rail}>
                  <MagnifyingGlass className={railIcon} aria-hidden />
                </SidebarMenuButton>
              </SidebarMenuItem>
            </SidebarMenu>
          ) : (
            <div className="relative px-1 pt-0.5">
              <MagnifyingGlass className="text-muted-foreground pointer-events-none absolute top-1/2 left-3.5 size-3.5 -translate-y-1/2" aria-hidden />
              <Input
                type="search"
                value={sidebarQuery}
                onChange={(e) => setSidebarQuery(e.target.value)}
                aria-label="Search sidebar"
                placeholder="Filter projects & chats…"
                className="bg-sidebar-accent/40 h-8 pr-7 pl-8 text-xs"
              />
              {sidebarQuery && (
                <button
                  type="button"
                  aria-label="Clear sidebar filter"
                  onClick={() => setSidebarQuery("")}
                  className="text-muted-foreground hover:text-foreground absolute top-1/2 right-2.5 grid size-5 -translate-y-1/2 place-items-center rounded"
                >
                  <X className="size-3" aria-hidden />
                </button>
              )}
            </div>
          )}
        </SidebarHeader>
        <SidebarContent className="px-0">
          <RailDivider />
          <SidebarGroup>
            <RailGroupLabel>Workspace</RailGroupLabel>
            <SidebarGroupContent>
              <SidebarMenu>
                {items.map((item) => (
                  <SidebarMenuItem key={item.to}>
                    <SidebarMenuButton
                      isActive={item.active}
                      tooltip={item.label}
                      className={rail}
                      render={<Link to={item.to} aria-label={collapsed ? item.label : undefined} aria-current={item.active ? "page" : undefined} onClick={() => setOpenMobile(false)} />}
                    >
                      <item.icon className={railIcon} weight={item.active ? "fill" : "regular"} aria-hidden />
                      <span className={cn(railLabel, "flex-1")}>{item.label}</span>
                      {!collapsed && item.liveStatus && item.liveStatus !== "off" && (
                        <span
                          aria-hidden
                          className={cn(
                            "size-2 shrink-0 rounded-full",
                            item.liveStatus === "deciding" ? "bg-sky-500 animate-pulse" : "bg-emerald-500",
                          )}
                        />
                      )}
                      {!collapsed && (item.badge ?? 0) > 0 && (
                        <Badge variant="secondary" className="h-4 min-w-4 px-1 text-[0.625rem] tabular-nums">
                          {item.badge}
                        </Badge>
                      )}
                    </SidebarMenuButton>
                  </SidebarMenuItem>
                ))}
              </SidebarMenu>
            </SidebarGroupContent>
          </SidebarGroup>
          {showProducts && (
            <>
              <RailDivider />
              <SidebarGroup>
                <RailGroupLabel>Products</RailGroupLabel>
                {products.length > 0 && (
                  <div className="absolute top-2 right-2 flex items-center gap-0.5 group-data-[collapsible=icon]:hidden">
                    <button
                      type="button"
                      aria-label="Collapse all product conversations"
                      title="Collapse all product conversations"
                      disabled={!hasOpenProducts}
                      onClick={() => setOpenProducts({})}
                      className="text-sidebar-foreground ring-sidebar-ring hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-2 grid size-6 place-items-center rounded-md outline-hidden transition-colors disabled:pointer-events-none disabled:opacity-40"
                    >
                      <ArrowsInLineVertical className="size-3.5" aria-hidden />
                    </button>
                    {user.operator && (
                      <button
                        type="button"
                        title="Connect or create product"
                        aria-label="Connect or create product"
                        onClick={() => {
                          setOpenMobile(false)
                          setConnectOpen(true)
                        }}
                        className="text-sidebar-foreground ring-sidebar-ring hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-2 grid size-6 place-items-center rounded-md outline-hidden transition-colors"
                      >
                        <Plus className="size-3.5" aria-hidden />
                      </button>
                    )}
                  </div>
                )}
                <SidebarGroupContent>
                  <SidebarMenu>
                    {products.length > 0 ? (
                      filteredProducts.length > 0 ? (
                        filteredProducts.map(({ name: p, convs }) => {
                          const active = activeProduct === p
                          const isOpen = query ? true : Boolean(openProducts[p])
                          const href = `/p/${encodeURIComponent(p)}`
                          return (
                            <SidebarMenuItem key={p}>
                              <SidebarMenuButton
                                isActive={active}
                                tooltip={p}
                                className={cn(rail, !collapsed && "pr-7")}
                                render={
                                  <Link
                                    to={href}
                                    title={collapsed ? undefined : p}
                                    aria-label={collapsed ? p : undefined}
                                    aria-current={active ? "page" : undefined}
                                    onClick={() => {
                                      setOpenMobile(false)
                                      setOpenProducts((prev) => ({ ...prev, [p]: active ? !prev[p] : true }))
                                    }}
                                  />
                                }
                              >
                                <span
                                  aria-hidden
                                  className={cn(
                                    "grid size-5 shrink-0 place-items-center rounded-md border font-mono text-[0.6875rem] font-semibold uppercase transition-colors group-data-[collapsible=icon]:size-6 group-data-[collapsible=icon]:text-xs",
                                    active
                                      ? "border-primary/40 bg-primary/15 text-primary group-data-[collapsible=icon]:border-transparent group-data-[collapsible=icon]:bg-transparent group-data-[collapsible=icon]:text-sidebar-primary-foreground"
                                      : "border-sidebar-border bg-sidebar-accent/60 text-sidebar-foreground/80",
                                  )}
                                >
                                  {p.slice(0, 1)}
                                </span>
                                <span className={cn(railLabel, "min-w-0 font-mono text-[0.8125rem]")}>{p}</span>
                              </SidebarMenuButton>
                              {!collapsed && (
                                <SidebarMenuAction
                                  type="button"
                                  aria-label={isOpen ? `Collapse ${p} conversations` : `Expand ${p} conversations`}
                                  aria-expanded={isOpen}
                                  onClick={() => setOpenProducts((prev) => ({ ...prev, [p]: !prev[p] }))}
                                >
                                  <CaretRight className={cn("size-3.5 transition-transform", isOpen && "rotate-90")} aria-hidden />
                                </SidebarMenuAction>
                              )}
                              {isOpen && !collapsed && (
                                <SidebarMenuSub>
                                  {convs.length > 0 ? (
                                    convs.map((conv) => {
                                      const convActive = conv.id === activeConvId
                                      const label = plainTitle(conv.title)
                                      return (
                                        <SidebarMenuSubItem key={conv.id}>
                                          <SidebarMenuSubButton
                                            isActive={convActive}
                                            render={
                                              <Link
                                                to={`/c/${conv.id}`}
                                                title={label}
                                                aria-current={convActive ? "page" : undefined}
                                                onClick={() => setOpenMobile(false)}
                                              />
                                            }
                                          >
                                            <StatusDot now={conv.now} />
                                            <span className="truncate">{label}</span>
                                          </SidebarMenuSubButton>
                                        </SidebarMenuSubItem>
                                      )
                                    })
                                  ) : (
                                    <li className="text-muted-foreground px-2 py-1 text-xs">No conversations yet</li>
                                  )}
                                </SidebarMenuSub>
                              )}
                            </SidebarMenuItem>
                          )
                        })
                      ) : (
                        !collapsed && (
                          <li className="space-y-1.5 px-3 py-2 text-xs">
                            <p className="text-muted-foreground">No matching projects or chats.</p>
                            <button
                              type="button"
                              onClick={() => setCommandOpen(true)}
                              className="text-primary font-medium hover:underline"
                            >
                              Search everything ({shortcut})
                            </button>
                          </li>
                        )
                      )
                    ) : (
                      <SidebarMenuItem>
                        <SidebarMenuButton
                          tooltip="Connect product"
                          aria-label={collapsed ? "Connect product" : undefined}
                          className={rail}
                          onClick={() => {
                            setOpenMobile(false)
                            setConnectOpen(true)
                          }}
                        >
                          <FolderPlus className={railIcon} aria-hidden />
                          <span className={railLabel}>Connect product</span>
                        </SidebarMenuButton>
                      </SidebarMenuItem>
                    )}

                    {!collapsed && filteredArchived.length > 0 && (
                      <SidebarMenuItem className="mt-1 pt-1">
                        <SidebarMenuButton
                          type="button"
                          onClick={() => setArchivedOpen((v) => !v)}
                          aria-expanded={query ? true : archivedOpen}
                          className="text-muted-foreground hover:text-foreground text-xs"
                        >
                          <Archive className={railIcon} aria-hidden />
                          <span className={railLabel}>Archived ({filteredArchived.length})</span>
                          <CaretRight className={cn("ml-auto size-3.5 transition-transform", (query || archivedOpen) && "rotate-90")} aria-hidden />
                        </SidebarMenuButton>
                        {(query || archivedOpen) && (
                          <SidebarMenuSub>
                            {filteredArchived.map((ap) => (
                              <SidebarMenuSubItem key={ap.name} className="flex items-center gap-1">
                                <SidebarMenuSubButton
                                  isActive={activeProduct === ap.name}
                                  className="min-w-0 flex-1"
                                  render={
                                    <Link
                                      to={`/p/${encodeURIComponent(ap.name)}`}
                                      onClick={() => setOpenMobile(false)}
                                    />
                                  }
                                >
                                  <span className="truncate font-mono text-xs">{ap.name}</span>
                                </SidebarMenuSubButton>
                                <button
                                  type="button"
                                  disabled={restoring === ap.name}
                                  aria-label={`Restore ${ap.name}`}
                                  title={`Restore ${ap.name}`}
                                  onClick={() => void restoreArchived(ap.name)}
                                  className="text-muted-foreground hover:text-foreground grid size-6 shrink-0 place-items-center rounded"
                                >
                                  <ArrowCounterClockwise className="size-3" aria-hidden />
                                </button>
                              </SidebarMenuSubItem>
                            ))}
                          </SidebarMenuSub>
                        )}
                      </SidebarMenuItem>
                    )}
                  </SidebarMenu>
                </SidebarGroupContent>
              </SidebarGroup>
            </>
          )}
        </SidebarContent>
        <SidebarFooter className="gap-1 border-t p-2">
          <SidebarMenu>
            <SidebarMenuItem>
              <UserMenu user={user} />
            </SidebarMenuItem>
          </SidebarMenu>
        </SidebarFooter>
        <SidebarRail />
      </Sidebar>
      {user.operator && (
        <ConnectProductDialog
          open={connectOpen}
          onOpenChange={setConnectOpen}
          connectedProducts={products}
          onCreated={(name) => {
            void fetchHome().catch(() => undefined)
            setOpenMobile(false)
            navigate(`/p/${encodeURIComponent(name)}`)
          }}
        />
      )}
    </>
  )
}

function Crumbs() {
  const { pathname } = useLocation()
  const home = useApp((s) => s.home)
  const parts: { label: string; to?: string; full?: string }[] = []
  const r = /^\/(?:c|r)\/([^/]+)(?:\/([a-z]+))?/.exec(pathname)
  const prod = productRoute(pathname)
  if (r) {
    const id = r[1] ?? ""
    const known = home?.requests.find((x) => x.id === id)
    const tab = requestTabs.find((t) => t.slug === (r[2] ?? ""))
    parts.push({ label: "Conversations", to: "/" }, { label: known ? plainTitle(known.title).slice(0, 40) : id, full: known?.fullTitle, to: tab && tab.slug !== "" ? `/c/${id}` : undefined })
    if (tab && tab.slug !== "") parts.push({ label: tab.label })
  } else if (prod?.preferences) {
    parts.push({ label: "Products" }, { label: prod.product, to: `/p/${encodeURIComponent(prod.product)}` }, { label: "Settings" })
  } else if (prod) parts.push({ label: "Products" }, { label: prod.product })
  else if (pathname.startsWith("/observer")) parts.push({ label: "Observer" })
  else if (pathname.startsWith("/scorecard")) parts.push({ label: "Scorecard" })
  else if (pathname.startsWith("/connections")) parts.push({ label: "Connections" })
  else if (pathname.startsWith("/access")) parts.push({ label: "People and teams" })
  else if (pathname.startsWith("/settings")) parts.push({ label: "Settings" })
  else if (pathname.startsWith("/profile")) parts.push({ label: "Observer profile" })
  else parts.push({ label: "New Conversation" })
  return (
    <Breadcrumb className="min-w-0">
      <BreadcrumbList className="flex-nowrap whitespace-nowrap">
        {parts.map((c, i) => {
          const last = i === parts.length - 1
          const middle = i > 0
          return (
            <BreadcrumbItem key={`${c.label}-${i}`} className={cn(i === 0 ? "shrink-0" : "min-w-0", !last && "hidden lg:flex")}>
              {last || !c.to ? (
                <TitleTip shown={c.label} full={c.full} render={<BreadcrumbPage tabIndex={c.full && plainTitle(c.full) !== c.label ? 0 : undefined} className={middle ? "truncate" : ""} />}>
                  {c.label}
                </TitleTip>
              ) : (
                <TitleTip shown={c.label} full={c.full} render={<BreadcrumbLink className={middle ? "truncate" : ""} render={<Link to={c.to} />} />}>
                  {c.label}
                </TitleTip>
              )}
              {!last && <BreadcrumbSeparator className="hidden shrink-0 lg:block" />}
            </BreadcrumbItem>
          )
        })}
      </BreadcrumbList>
    </Breadcrumb>
  )
}

function SearchBar() {
  const setCommandOpen = useApp((s) => s.setCommandOpen)
  return (
    <>
      <button
        type="button"
        onClick={() => setCommandOpen(true)}
        className="border-input bg-background text-muted-foreground hover:bg-accent focus-visible:ring-ring/50 hidden h-8 min-w-0 flex-[2] basis-0 items-center gap-2 rounded-lg border px-3 text-sm outline-none focus-visible:ring-2 md:flex md:max-w-md"
      >
        <MagnifyingGlass className="size-4 shrink-0" aria-hidden />
        <span className="min-w-0 flex-1 truncate text-left">Search conversations, tabs and pages</span>
        <kbd className="bg-muted rounded border px-1.5 font-mono text-[0.625rem]">{shortcut}</kbd>
      </button>
      <button
        type="button"
        aria-label="Search"
        onClick={() => setCommandOpen(true)}
        className="text-muted-foreground hover:bg-accent focus-visible:ring-ring/50 grid size-8 place-items-center rounded-lg outline-none focus-visible:ring-2 md:hidden"
      >
        <MagnifyingGlass className="size-4" aria-hidden />
      </button>
    </>
  )
}

export function AppShell({ user }: { user: SignedIn }) {
  const [slot, setSlot] = useState<HTMLElement | null>(null)
  return (
    <SidebarProvider defaultOpen={!document.cookie.split("; ").includes("sidebar_state=false")} className="h-dvh min-h-0 overflow-hidden">
      <a href="#main" className="bg-primary text-primary-foreground sr-only z-50 rounded-lg px-3 py-2 text-sm focus:not-sr-only focus:fixed focus:top-2 focus:left-2">
        Skip to content
      </a>
      <AppSidebar user={user} />
      <SidebarInset className="flex h-dvh min-w-0 flex-1 flex-col overflow-hidden">
        <header className="bg-background flex h-12 shrink-0 items-center gap-3 border-b px-3">
          <SidebarTrigger aria-label="Open menu" className="lg:hidden" />
          <div className="min-w-0 flex-1 basis-0 overflow-hidden">
            <Crumbs />
          </div>
          <SearchBar />
          <div ref={setSlot} className="flex min-w-fit flex-1 basis-0 items-center justify-end gap-2" />
          <NotificationMenu />
        </header>
        <SlotContext.Provider value={slot}>
          <div id="main" tabIndex={-1} className="min-h-0 flex-1 overflow-y-auto overscroll-contain outline-none">
            <ErrorBoundary>
              <Suspense fallback={<div className="p-6"><PageSkeleton /></div>}>
                <Outlet />
              </Suspense>
            </ErrorBoundary>
          </div>
        </SlotContext.Provider>
      </SidebarInset>
      <CommandMenu user={user} />
      <ObserverBubble operator={user.operator} />
      <ProductSync />
      <Toaster besideBubble />
    </SidebarProvider>
  )
}
