import {
  Archive,
  ArrowClockwise,
  ArrowCounterClockwise,
  ArrowsInLineVertical,
  Buildings,
  CaretRight,
  CaretUpDown,
  Check,
  Eye,
  FolderPlus,
  Gauge,
  GearSix,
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
  UsersThree,
  WarningCircle,
  X,
  type Icon,
} from "@phosphor-icons/react"
import { Suspense, createContext, useContext, useEffect, useMemo, useState, type ReactNode } from "react"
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
import { Input } from "@/components/optics/input"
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
import { CreateTeamDialog } from "@/pages/team"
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

function UserMenu({ user }: { user: SignedIn }) {
  const navigate = useNavigate()
  const signOut = useSignOut()
  const pref = useApp((s) => s.themePref)
  const setPref = useApp((s) => s.setThemePref)
  const setSession = useApp((s) => s.setSession)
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
  const activeTeam = useApp((s) => s.activeTeam)
  const setActiveTeam = useApp((s) => s.setActiveTeam)
  const setCommandOpen = useApp((s) => s.setCommandOpen)
  const observer = useObserver()
  const approvals = useApprovals()
  const [connectOpen, setConnectOpen] = useState(false)
  const [createTeamOpen, setCreateTeamOpen] = useState(false)
  const [openProducts, setOpenProducts] = useState<Record<string, boolean>>({})
  const [prevConvProduct, setPrevConvProduct] = useState<string | null>(null)
  const [prevActiveProduct, setPrevActiveProduct] = useState<string | null>(null)
  const [sidebarQuery, setSidebarQuery] = useState("")
  const [archivedOpen, setArchivedOpen] = useState(false)
  const [restoring, setRestoring] = useState<string | null>(null)
  const [refreshingProducts, setRefreshingProducts] = useState(false)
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
      const head = heads[r.id]
      const product = head?.product && products.includes(head.product) ? head.product : r.product || ""
      const list = map.get(product) ?? []
      list.push({
        id: r.id,
        title: head?.title || r.title,
        now: head?.now ?? r.now,
        updated: r.updated,
      })
      map.set(product, list)
    }
    for (const list of map.values()) {
      list.sort((a, b) => b.updated - a.updated)
    }
    if (activeConvId && (activeConvProduct || heads[activeConvId])) {
      const product = activeConvProduct ?? ""
      const list = map.get(product) ?? []
      if (!list.some((c) => c.id === activeConvId)) {
        const head = heads[activeConvId]
        map.set(product, [
          { id: activeConvId, title: head?.title || activeConvId, now: head?.now || "", updated: Number.MAX_SAFE_INTEGER },
          ...list,
        ])
      }
    }
    return map
  }, [home?.requests, activeConvId, activeConvProduct, heads, products])

  const query = sidebarQuery.trim().toLowerCase()
  const teamsList = home?.teams ?? []
  const currentTeam = activeTeam ? teamsList.find((t) => t.slug === activeTeam) ?? null : null
  const productTeams = home?.productTeams
  const teamScopedProducts = useMemo(() => {
    if (!activeTeam || !productTeams) return products
    return products.filter((p) => productTeams[p] === activeTeam)
  }, [activeTeam, productTeams, products])

  const filteredProducts = useMemo(() => {
    if (!query) {
      return teamScopedProducts.map((p) => ({
        name: p,
        convs: conversationsByProduct.get(p) ?? [],
      }))
    }
    return teamScopedProducts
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
  }, [teamScopedProducts, conversationsByProduct, query])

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
  const drafts = activeTeam ? [] : (conversationsByProduct.get("") ?? []).filter(
    (c) => !query || plainTitle(c.title).toLowerCase().includes(query) || c.id.toLowerCase().includes(query),
  )
  const showProducts = products.length > 0 || archivedProducts.length > 0 || drafts.length > 0 || user.operator
  const observerPending = approvals.data?.pending?.length ?? 0
  const observerStatus = observer.data?.status ?? "off"

  const items: { to: string; label: string; icon: Icon; active: boolean; badge?: number; liveStatus?: string }[] = [
    { to: "/", label: "New Conversation", icon: NotePencil, active: pathname === "/" },
    { to: "/teams", label: "Teams", icon: Buildings, active: pathname === "/teams" || pathname.startsWith("/t/") },
    { to: "/observer", label: "Observer", icon: Eye, active: pathname.startsWith("/observer"), badge: observerPending, liveStatus: observerStatus },
  ]
  if (user.operator) {
    items.push(
      { to: "/usage", label: "Usage", icon: Gauge, active: pathname.startsWith("/usage") || pathname.startsWith("/scorecard") },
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
            <div className="space-y-1.5 px-1 pt-0.5">
              {(teamsList.length > 0 || user.operator) && (
                <DropdownMenu>
                  <DropdownMenuTrigger
                    render={
                      <button
                        type="button"
                        aria-label="Switch team workspace"
                        className="border-sidebar-border bg-sidebar-accent/40 hover:bg-sidebar-accent focus-visible:ring-ring/50 flex h-8 w-full items-center justify-between gap-2 rounded-lg border px-2.5 text-xs font-medium outline-none focus-visible:ring-2"
                      >
                        <span className="flex min-w-0 items-center gap-2">
                          <span className="bg-primary/15 text-primary grid size-4 shrink-0 place-items-center rounded text-[0.625rem] font-semibold uppercase">
                            {currentTeam ? currentTeam.name.slice(0, 1) : "*"}
                          </span>
                          <span className="truncate">{currentTeam ? currentTeam.name : "All Teams"}</span>
                        </span>
                        <CaretUpDown className="text-muted-foreground size-3.5 shrink-0" aria-hidden />
                      </button>
                    }
                  />
                  <DropdownMenuContent align="start" className="min-w-56">
                    <DropdownMenuLabel className="text-xs">Team workspace</DropdownMenuLabel>
                    <DropdownMenuItem onClick={() => setActiveTeam(null)}>
                      <span className="flex flex-1 items-center justify-between gap-2">
                        <span>All Teams</span>
                        {!activeTeam && <Check className="size-3.5" aria-hidden />}
                      </span>
                    </DropdownMenuItem>
                    {teamsList.length > 0 && <DropdownMenuSeparator />}
                    {teamsList.map((t) => (
                      <DropdownMenuItem
                        key={t.slug}
                        onClick={() => {
                          setActiveTeam(t.slug)
                          setOpenMobile(false)
                          navigate(`/t/${encodeURIComponent(t.slug)}`)
                        }}
                      >
                        <span className="flex flex-1 items-center justify-between gap-2">
                          <span className="truncate">{t.name}</span>
                          <span className="text-muted-foreground flex items-center gap-1.5 text-xs">
                            <span>{t.productCount}</span>
                            {activeTeam === t.slug && <Check className="size-3.5" aria-hidden />}
                          </span>
                        </span>
                      </DropdownMenuItem>
                    ))}
                    <DropdownMenuSeparator />
                    <DropdownMenuItem onClick={() => navigate("/teams")}>
                      <Buildings aria-hidden /> Manage teams
                    </DropdownMenuItem>
                    {user.operator && (
                      <DropdownMenuItem onClick={() => setCreateTeamOpen(true)}>
                        <Plus aria-hidden /> Create team
                      </DropdownMenuItem>
                    )}
                  </DropdownMenuContent>
                </DropdownMenu>
              )}
              <div className="relative">
                <MagnifyingGlass className="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2" aria-hidden />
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
                    className="text-muted-foreground hover:text-foreground absolute top-1/2 right-1.5 grid size-5 -translate-y-1/2 place-items-center rounded"
                  >
                    <X className="size-3" aria-hidden />
                  </button>
                )}
              </div>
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
                <div className="absolute top-2 right-2 flex items-center gap-0.5 group-data-[collapsible=icon]:hidden">
                  <button
                    type="button"
                    aria-label="Refresh products"
                    title="Sync products from cloud"
                    disabled={refreshingProducts}
                    onClick={() => {
                      setRefreshingProducts(true)
                      void refreshProducts({ syncHome: true }).finally(() => setRefreshingProducts(false))
                    }}
                    className="text-sidebar-foreground ring-sidebar-ring hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-2 grid size-6 place-items-center rounded-md outline-hidden transition-colors disabled:opacity-50"
                  >
                    <ArrowClockwise className={cn("size-3.5", refreshingProducts && "animate-spin")} aria-hidden />
                  </button>
                  {products.length > 0 && (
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
                  )}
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
                    ) : user.operator && (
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

                    {!collapsed && drafts.length > 0 && (
                      <SidebarMenuItem className="mt-1">
                        <span className="text-muted-foreground block px-2 py-1 text-xs">Draft conversations</span>
                        <SidebarMenuSub>
                          {drafts.map((draft) => {
                            const active = draft.id === activeConvId
                            const title = plainTitle(draft.title)
                            return (
                              <SidebarMenuSubItem key={draft.id}>
                                <SidebarMenuSubButton
                                  isActive={active}
                                  render={
                                    <Link
                                      to={`/c/${encodeURIComponent(draft.id)}`}
                                      title={title}
                                      aria-current={active ? "page" : undefined}
                                      onClick={() => setOpenMobile(false)}
                                    />
                                  }
                                >
                                  <StatusDot now={draft.now} />
                                  <span className="truncate">{title}</span>
                                </SidebarMenuSubButton>
                              </SidebarMenuSubItem>
                            )
                          })}
                        </SidebarMenuSub>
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
        <>
          <ConnectProductDialog
            open={connectOpen}
            onOpenChange={setConnectOpen}
            connectedProducts={products}
            defaultTeam={activeTeam ?? undefined}
            onCreated={(name) => {
              void fetchHome().catch(() => undefined)
              setOpenMobile(false)
              navigate(`/p/${encodeURIComponent(name)}`)
            }}
          />
          <CreateTeamDialog
            open={createTeamOpen}
            onOpenChange={setCreateTeamOpen}
            onCreated={(slug) => {
              setActiveTeam(slug)
              setOpenMobile(false)
              navigate(`/t/${encodeURIComponent(slug)}`)
            }}
          />
        </>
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
  const teamMatch = /^\/t\/([^/]+)/.exec(pathname)
  if (r) {
    const id = r[1] ?? ""
    const known = home?.requests.find((x) => x.id === id)
    const tab = requestTabs.find((t) => t.slug === (r[2] ?? ""))
    parts.push({ label: "Conversations", to: "/" }, { label: known ? plainTitle(known.title).slice(0, 40) : id, full: known?.fullTitle, to: tab && tab.slug !== "" ? `/c/${id}` : undefined })
    if (tab && tab.slug !== "") parts.push({ label: tab.label })
  } else if (teamMatch?.[1]) {
    parts.push({ label: "Teams", to: "/teams" }, { label: decodeSegment(teamMatch[1]) })
  } else if (pathname === "/teams") {
    parts.push({ label: "Teams" })
  } else if (prod?.preferences) {
    parts.push({ label: "Products" }, { label: prod.product, to: `/p/${encodeURIComponent(prod.product)}` }, { label: "Settings" })
  } else if (prod) parts.push({ label: "Products" }, { label: prod.product })
  else if (pathname.startsWith("/observer")) parts.push({ label: "Observer" })
  else if (pathname.startsWith("/usage") || pathname.startsWith("/scorecard")) parts.push({ label: "Usage" })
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

function MobileSidebarTrigger() {
  const { isMobile } = useSidebar()
  if (isMobile === false) return null
  return <SidebarTrigger aria-label="Open menu" className={isMobile === null ? "lg:hidden" : undefined} />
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
        {user.environment === "staging" && (
          <div
            role="status"
            className="flex flex-wrap items-center justify-between gap-2 border-b border-amber-500/30 bg-amber-500/15 px-3 py-1.5 text-xs text-amber-950 dark:text-amber-200"
          >
            <div className="flex items-center gap-2 font-medium">
              <WarningCircle className="size-4 shrink-0" aria-hidden />
              <span className="rounded bg-amber-500/25 px-1.5 py-0.5 font-mono text-[0.6875rem] font-semibold uppercase tracking-wide">
                Staging sandbox
              </span>
              <span>
                Safe test environment · state branch <code className="font-mono">{user.stateBranch || "staging"}</code> — production projects are isolated
              </span>
            </div>
          </div>
        )}
        <header className="bg-background flex h-12 shrink-0 items-center gap-3 border-b px-3">
          <MobileSidebarTrigger />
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
