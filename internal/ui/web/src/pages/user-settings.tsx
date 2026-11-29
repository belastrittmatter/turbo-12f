import { Buildings, Eye, GithubLogo, Key, LinkSimple, PlugsConnected, Plus, ShieldCheck, SignOut, Trash, UserCircle, WarningCircle } from "@phosphor-icons/react"
import { useEffect, useState, type FormEvent } from "react"
import { Link, Navigate, useNavigate, useSearchParams } from "react-router"

import { api } from "@/api/client"
import type { AccountSettingsPage } from "@/api/types"
import { Confirm } from "@/components/confirm"
import { Loaded, PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { Button, buttonVariants } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { formatTime } from "@/lib/format"
import { githubLinkUrl, githubOutcome } from "@/lib/github-signin"
import { useApp } from "@/lib/store"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"
import { CreateTeamDialog } from "@/pages/team"

type SettingsTab = "general" | "teams" | "security" | "danger"

const tabs: { id: SettingsTab; label: string; icon: typeof UserCircle }[] = [
  { id: "general", label: "General", icon: UserCircle },
  { id: "teams", label: "Teams & projects", icon: Buildings },
  { id: "security", label: "Security", icon: Key },
  { id: "danger", label: "Delete account", icon: Trash },
]

function initialsOf(label: string): string {
  const parts = label.replace(/@.*$/, "").split(/[\s._-]+/).filter(Boolean)
  return ((parts[0]?.[0] ?? "?") + (parts.length > 1 ? (parts[1]?.[0] ?? "") : "")).toUpperCase()
}

function escapeRegExp(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")
}

function GeneralPanel({ d, refetch }: { d: AccountSettingsPage; refetch: () => void }) {
  const setSession = useApp((s) => s.setSession)
  const [name, setName] = useState(d.displayName ?? "")
  const [handle, setHandle] = useState(d.handle ?? "")
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState("")

  const cleanHandle = handle.trim().replace(/^@/, "").toLowerCase()
  const dirty = name.trim() !== (d.displayName ?? "") || cleanHandle !== (d.handle ?? "")

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setSaving(true)
    setError("")
    try {
      const res = await api.post<{ notice: string; displayName: string; handle: string }>("/api/account/general", {
        displayName: name.trim(),
        handle: cleanHandle,
      })
      toast.success(res.notice)
      setName(res.displayName)
      setHandle(res.handle)
      setSession(await api.session())
      refetch()
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not save your details.")
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="grid max-w-3xl gap-5">
      <Card className="p-5">
        <div className="mb-4 flex items-center gap-3">
          <span
            aria-hidden
            className="bg-primary/10 text-primary border-primary/20 grid size-12 shrink-0 place-items-center rounded-full border text-base font-semibold"
          >
            {initialsOf(d.displayName || d.email)}
          </span>
          <div className="min-w-0">
            <h2 className="truncate text-sm font-semibold">{d.displayName || d.email}</h2>
            <p className="text-muted-foreground text-xs">
              Member since {formatTime(d.created)}
              {d.operator && (
                <Badge variant="default" className="ml-2 gap-1 align-middle">
                  <ShieldCheck className="size-3" aria-hidden /> Operator
                </Badge>
              )}
            </p>
          </div>
        </div>
        <form onSubmit={(e) => void submit(e)} className="grid max-w-md gap-4">
          <div className="grid gap-1.5">
            <Label htmlFor="settings-name">Name</Label>
            <Input id="settings-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="How teammates see you" maxLength={120} autoComplete="name" />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="settings-handle">Handle</Label>
            <div className="relative">
              <span aria-hidden className="text-muted-foreground pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 font-mono text-sm">
                @
              </span>
              <Input
                id="settings-handle"
                value={handle.replace(/^@/, "")}
                onChange={(e) => setHandle(e.target.value)}
                placeholder="your-handle"
                className="pl-7 font-mono"
                maxLength={30}
                autoComplete="off"
                aria-describedby="settings-handle-help"
              />
            </div>
            <p id="settings-handle-help" className="text-muted-foreground text-xs">
              2–30 lowercase letters, digits, hyphens or underscores. Teammates can invite you with it instead of your email.
            </p>
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="settings-email">Email</Label>
            <Input id="settings-email" value={d.email} readOnly disabled />
            <p className="text-muted-foreground text-xs">Your email is how you sign in. It cannot be changed here.</p>
          </div>
          {error && (
            <p role="alert" className="text-danger text-xs">
              {error}
            </p>
          )}
          <div>
            <Button type="submit" size="sm" disabled={saving || !dirty}>
              {saving ? "Saving…" : "Save changes"}
            </Button>
          </div>
        </form>
      </Card>

      {d.operator && (
        <Card className="p-5">
          <h2 className="mb-1 text-sm font-semibold">Operator tools</h2>
          <p className="text-muted-foreground mb-4 text-xs">Manage connected AI tools and the Observer.</p>
          <div className="flex flex-wrap gap-2">
            <Button render={<Link to="/connections" />} variant="outline" size="sm">
              <PlugsConnected aria-hidden /> Connections
            </Button>
            <Button render={<Link to="/observer" />} variant="outline" size="sm">
              <Eye aria-hidden /> Observer console
            </Button>
          </div>
        </Card>
      )}
    </div>
  )
}

function MembershipsPanel({ d }: { d: AccountSettingsPage }) {
  const navigate = useNavigate()
  const setActiveTeam = useApp((s) => s.setActiveTeam)
  const [createOpen, setCreateOpen] = useState(false)

  return (
    <div className="grid max-w-3xl gap-5">
      <CreateTeamDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        onCreated={(slug) => {
          setActiveTeam(slug)
          navigate(`/t/${encodeURIComponent(slug)}/people`)
        }}
      />
      <Card className="p-5">
        <div className="mb-3 flex items-center justify-between gap-3">
          <h2 className="text-sm font-semibold">Teams ({d.teams.length})</h2>
          <Button type="button" variant="outline" size="xs" onClick={() => setCreateOpen(true)}>
            <Plus aria-hidden /> Create team
          </Button>
        </div>
        {d.teams.length === 0 ? (
          <Empty className="border">
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <Buildings />
              </EmptyMedia>
              <EmptyTitle>You are not on a team yet</EmptyTitle>
              <EmptyDescription>Create a team to share projects with other people, or ask a team owner to invite you.</EmptyDescription>
            </EmptyHeader>
            <EmptyContent>
              <Button type="button" onClick={() => setCreateOpen(true)}>
                <Plus aria-hidden /> Create a team
              </Button>
            </EmptyContent>
          </Empty>
        ) : (
          <ul className="divide-y rounded-lg border" aria-label="Your teams">
            {d.teams.map((t) => (
              <li key={t.slug} className="flex flex-wrap items-center justify-between gap-3 px-3.5 py-2.5 text-sm">
                <div className="min-w-0">
                  <Link to={`/t/${encodeURIComponent(t.slug)}`} className="block truncate font-medium hover:underline">
                    {t.name}
                  </Link>
                  <span className="text-muted-foreground text-xs">
                    {t.memberCount} {t.memberCount === 1 ? "member" : "members"}
                  </span>
                </div>
                <div className="flex items-center gap-2">
                  <Badge variant="secondary" className="capitalize">
                    {t.role}
                  </Badge>
                  {t.canManage && (
                    <Button render={<Link to={`/t/${encodeURIComponent(t.slug)}/people`} />} variant="outline" size="xs">
                      Manage people
                    </Button>
                  )}
                </div>
              </li>
            ))}
          </ul>
        )}
      </Card>

      <Card className="p-5">
        <h2 className="mb-3 text-sm font-semibold">Projects ({d.projects.length})</h2>
        {d.projects.length === 0 ? (
          <p className="text-muted-foreground text-sm">You do not have access to any project yet.</p>
        ) : (
          <ul className="divide-y rounded-lg border" aria-label="Your projects">
            {d.projects.map((p) => (
              <li key={p.name} className="flex flex-wrap items-center justify-between gap-3 px-3.5 py-2.5 text-sm">
                <div className="min-w-0">
                  <Link to={`/p/${encodeURIComponent(p.name)}`} className="block truncate font-mono font-medium hover:underline">
                    {p.name}
                  </Link>
                  <span className="text-muted-foreground text-xs">
                    {p.via === "operator" ? "Operator access" : p.via === "team" && p.team ? `Through team ${p.team.name}` : "Shared with you directly"}
                  </span>
                </div>
                <Badge variant={p.level === "editor" ? "default" : "secondary"} className="capitalize">
                  {p.level}
                </Badge>
              </li>
            ))}
          </ul>
        )}
      </Card>
    </div>
  )
}

function SecurityPanel({ d, refetch }: { d: AccountSettingsPage; refetch: () => void }) {
  const session = useApp((s) => s.session)
  const setSession = useApp((s) => s.setSession)
  const [current, setCurrent] = useState("")
  const [password, setPassword] = useState("")
  const [confirm, setConfirm] = useState("")
  const [pwError, setPwError] = useState("")
  const [savingPw, setSavingPw] = useState(false)
  const [linkingTs, setLinkingTs] = useState(false)

  if (!session?.signedIn) return null

  const submitPassword = async (e: FormEvent) => {
    e.preventDefault()
    if (password !== confirm) {
      setPwError("The two passwords do not match.")
      return
    }
    setSavingPw(true)
    setPwError("")
    try {
      const body: Record<string, string> = { password }
      if (session.hasPassword) body.current = current
      const res = await api.post<{ ok: boolean; notice: string }>("/api/account/password", body)
      toast.success(res.notice)
      setSession(await api.session())
      refetch()
      setCurrent("")
      setPassword("")
      setConfirm("")
    } catch (err) {
      setPwError(err instanceof Error ? err.message : "Could not save password.")
    } finally {
      setSavingPw(false)
    }
  }

  const linkCurrentTailscale = async () => {
    setLinkingTs(true)
    try {
      const res = await api.post<{ ok: boolean; notice: string }>("/api/account/tailscale", {})
      toast.success(res.notice)
      setSession(await api.session())
      refetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not link Tailscale login.")
    } finally {
      setLinkingTs(false)
    }
  }

  const unlinkTailscale = async () => {
    setLinkingTs(true)
    try {
      const res = await api.post<{ ok: boolean; notice: string }>("/api/account/tailscale", { unlink: "1" })
      toast.success(res.notice)
      setSession(await api.session())
      refetch()
      return true
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not unlink Tailscale login.")
      return false
    } finally {
      setLinkingTs(false)
    }
  }

  const disconnectGitHub = async () => {
    try {
      const res = await api.post<{ ok: boolean; notice: string }>("/api/account/github/disconnect", {})
      toast.success(res.notice)
      refetch()
      return true
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not disconnect GitHub.")
      return false
    }
  }

  const signOutOthers = async () => {
    try {
      const res = await api.post<{ notice: string }>("/api/account/sessions/revoke", {})
      toast.success(res.notice)
      refetch()
      return true
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not sign out other sessions.")
      return false
    }
  }

  return (
    <div className="grid max-w-3xl gap-5">
      <Card className="p-5">
        <div className="mb-4 flex items-center gap-2">
          <Key className="size-4" aria-hidden />
          <div>
            <h2 className="text-sm font-semibold">{session.hasPassword ? "Change password" : "Set a password"}</h2>
            <p className="text-muted-foreground text-xs">
              {session.hasPassword ? "Update the password used for email sign-in." : "Add a password so you can sign in with your email address."}
            </p>
          </div>
        </div>
        <form onSubmit={(e) => void submitPassword(e)} className="grid max-w-md gap-3">
          {session.hasPassword && (
            <div className="grid gap-1.5">
              <Label htmlFor="settings-current-password">Current password</Label>
              <Input
                id="settings-current-password"
                type="password"
                value={current}
                onChange={(e) => setCurrent(e.target.value)}
                required
                autoComplete="current-password"
              />
            </div>
          )}
          <div className="grid gap-1.5">
            <Label htmlFor="settings-new-password">New password (8+ characters)</Label>
            <Input
              id="settings-new-password"
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              required
              minLength={8}
              placeholder="At least 8 characters"
              autoComplete="new-password"
            />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="settings-confirm-password">Confirm password</Label>
            <Input
              id="settings-confirm-password"
              type="password"
              value={confirm}
              onChange={(e) => setConfirm(e.target.value)}
              required
              minLength={8}
              autoComplete="new-password"
            />
          </div>
          {pwError && (
            <p role="alert" className="text-danger text-xs">
              {pwError}
            </p>
          )}
          <div>
            <Button type="submit" size="sm" disabled={savingPw}>
              {savingPw ? "Saving…" : session.hasPassword ? "Update password" : "Save password"}
            </Button>
          </div>
        </form>
      </Card>

      <Card className="p-5">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-1">
            <div className="flex items-center gap-2">
              <LinkSimple className="size-4" aria-hidden />
              <h2 className="text-sm font-semibold">Tailscale sign-in</h2>
              {session.tailscale && <Badge variant="secondary">Linked</Badge>}
            </div>
            {session.tailscale ? (
              <p className="text-muted-foreground text-xs">
                Linked to <span className="text-foreground font-mono">{session.tailscale}</span> for automatic sign-in over Tailscale Serve.
              </p>
            ) : session.currentTailscale ? (
              <p className="text-muted-foreground text-xs">
                Detected Tailscale session <span className="text-foreground font-mono">{session.currentTailscale}</span>. Link it to sign in automatically.
              </p>
            ) : (
              <p className="text-muted-foreground text-xs">
                No Tailscale login linked. Open the factory through Tailscale Serve to link it, or ask an Operator to link it from your team's People tab.
              </p>
            )}
          </div>
          <div className="flex items-center gap-2">
            {session.currentTailscale && session.currentTailscale !== session.tailscale && (
              <Button type="button" variant="outline" size="sm" disabled={linkingTs} onClick={() => void linkCurrentTailscale()}>
                <LinkSimple aria-hidden /> Link {session.currentTailscale}
              </Button>
            )}
            {session.tailscale && (
              <Confirm
                trigger={
                  <Button type="button" variant="outline" size="sm" className="text-danger" disabled={linkingTs}>
                    Unlink Tailscale
                  </Button>
                }
                title="Unlink Tailscale login?"
                description={`Remove ${session.tailscale} from automatic Tailscale Serve sign-in for your account.`}
                confirmLabel="Unlink"
                destructive
                onConfirm={unlinkTailscale}
              />
            )}
          </div>
        </div>
      </Card>

      {(d.githubEnabled || d.githubLogin) && (
        <Card className="p-5">
          <div className="flex flex-wrap items-start justify-between gap-4">
            <div className="space-y-1">
              <div className="flex items-center gap-2">
                <GithubLogo className="size-4" aria-hidden />
                <h2 className="text-sm font-semibold">GitHub sign-in</h2>
                {d.githubLogin && <Badge variant="secondary">Connected</Badge>}
              </div>
              {d.githubLogin ? (
                <p className="text-muted-foreground text-xs">
                  Connected to <span className="text-foreground font-mono">@{d.githubLogin}</span>. You can sign in with GitHub.
                </p>
              ) : (
                <p className="text-muted-foreground text-xs">
                  Connect your GitHub account to sign in with it. The factory only reads your GitHub id and your verified email addresses.
                </p>
              )}
            </div>
            <div className="flex items-center gap-2">
              {d.githubLogin ? (
                <Confirm
                  trigger={
                    <Button type="button" variant="outline" size="sm" className="text-danger">
                      Disconnect GitHub
                    </Button>
                  }
                  title="Disconnect GitHub?"
                  description={`Remove @${d.githubLogin} from your account. You will no longer be able to sign in with it.`}
                  confirmLabel="Disconnect"
                  destructive
                  onConfirm={disconnectGitHub}
                />
              ) : (
                <a href={githubLinkUrl} className={buttonVariants({ variant: "outline", size: "sm" })}>
                  <GithubLogo aria-hidden /> Connect GitHub
                </a>
              )}
            </div>
          </div>
        </Card>
      )}

      <Card className="p-5">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-1">
            <div className="flex items-center gap-2">
              <SignOut className="size-4" aria-hidden />
              <h2 className="text-sm font-semibold">Other sessions</h2>
            </div>
            <p className="text-muted-foreground text-xs">
              {d.otherSessions === 0
                ? "You are signed in on this device only."
                : `You are also signed in on ${d.otherSessions} other ${d.otherSessions === 1 ? "session" : "sessions"}. Sign them out if you do not recognize them.`}
            </p>
          </div>
          <Confirm
            trigger={
              <Button type="button" variant="outline" size="sm" disabled={d.otherSessions === 0}>
                Sign out other sessions
              </Button>
            }
            title="Sign out your other sessions?"
            description="Every other browser and device is signed out. This one stays signed in."
            confirmLabel="Sign them out"
            destructive
            onConfirm={signOutOthers}
          />
        </div>
      </Card>
    </div>
  )
}

function DangerPanel({ d, refetch }: { d: AccountSettingsPage; refetch: () => void }) {
  const setSession = useApp((s) => s.setSession)
  const expected = d.handle ? `@${d.handle}` : d.email
  const blocked = d.deleteBlockers.length > 0

  const deleteAccount = async (typed: string): Promise<boolean> => {
    try {
      await api.post<{ notice: string }>("/api/account/delete", { confirm: typed })
      toast.success("Your account was deleted.")
      setSession(await api.session())
      return true
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not delete your account.")
      refetch()
      return false
    }
  }

  return (
    <div className="grid max-w-3xl gap-5">
      <Card className="border-destructive/30 p-5">
        <div className="mb-3 flex items-center gap-2">
          <Trash className="text-danger size-4" aria-hidden />
          <h2 className="text-sm font-semibold">Delete your account</h2>
        </div>
        <p className="text-muted-foreground mb-4 max-w-xl text-sm text-pretty">
          This removes your account, your team and project memberships, your saved Observer profile and every session. Conversations you opened stay with their projects. It cannot be undone.
        </p>
        {blocked && (
          <Alert variant="destructive" className="mb-4">
            <WarningCircle aria-hidden />
            <AlertTitle>You cannot delete your account yet</AlertTitle>
            <AlertDescription>
              <ul className="list-disc space-y-1 pl-4">
                {d.deleteBlockers.map((msg) => (
                  <li key={msg}>{msg}</li>
                ))}
              </ul>
              {d.teams.some((t) => t.canManage) && (
                <div className="mt-2 flex flex-wrap gap-2">
                  {d.teams
                    .filter((t) => t.role === "owner")
                    .map((t) => (
                      <Button key={t.slug} render={<Link to={`/t/${encodeURIComponent(t.slug)}/people`} />} variant="outline" size="xs">
                        Open {t.name} people
                      </Button>
                    ))}
                </div>
              )}
            </AlertDescription>
          </Alert>
        )}
        <Confirm
          trigger={
            <Button type="button" variant="destructive" size="sm" disabled={blocked}>
              <Trash aria-hidden /> Delete account
            </Button>
          }
          title="Delete your account?"
          description="This permanently removes your account and memberships. You will be signed out everywhere."
          confirmLabel="Delete my account"
          destructive
          field={{
            label: `Type ${expected} to confirm`,
            placeholder: expected,
            pattern: d.handle ? `@?${escapeRegExp(d.handle)}` : escapeRegExp(d.email),
          }}
          onConfirm={deleteAccount}
        />
      </Card>
    </div>
  )
}

export function UserSettingsPageView() {
  const session = useApp((s) => s.session)
  const [params, setParams] = useSearchParams()
  const page = usePage<AccountSettingsPage>("/api/account/settings", 15000)
  const githubCode = params.get("github")
  useEffect(() => {
    const outcome = githubOutcome(githubCode)
    if (!outcome) return
    if (outcome.ok) toast.success(outcome.message)
    else toast.error(outcome.message)
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev)
        next.delete("github")
        return next
      },
      { replace: true },
    )
  }, [githubCode, setParams])

  const raw = params.get("tab")
  if (raw === "observer") {
    return <Navigate to="/observer?tab=profile" replace />
  }
  const tab: SettingsTab = tabs.find((t) => t.id === raw)?.id ?? "general"

  const selectTab = (next: SettingsTab) => {
    const nextParams = new URLSearchParams(params)
    if (next === "general") nextParams.delete("tab")
    else nextParams.set("tab", next)
    setParams(nextParams, { replace: true })
  }

  if (!session?.signedIn) return null

  return (
    <PageBody>
      <PageHeader title="Settings" description="Your details, the teams and projects you belong to, and how you sign in." />

      <div role="tablist" aria-label="User settings sections" className="mb-6 flex flex-wrap gap-2 border-b pb-3">
        {tabs.map((item) => {
          const Glyph = item.icon
          const active = tab === item.id
          return (
            <button
              key={item.id}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => selectTab(item.id)}
              className={cn(
                "focus-visible:ring-ring/50 inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-sm font-medium transition-colors outline-none focus-visible:ring-2",
                active ? "bg-foreground text-background border-foreground" : "text-muted-foreground hover:bg-accent hover:text-foreground",
              )}
            >
              <Glyph className="size-4" aria-hidden />
              {item.label}
            </button>
          )
        })}
      </div>

      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => (
          <>
            {tab === "general" && <GeneralPanel key={`${d.displayName ?? ""}|${d.handle ?? ""}`} d={d} refetch={page.refetch} />}
            {tab === "teams" && <MembershipsPanel d={d} />}
            {tab === "security" && <SecurityPanel d={d} refetch={page.refetch} />}
            {tab === "danger" && <DangerPanel d={d} refetch={page.refetch} />}
          </>
        )}
      </Loaded>
    </PageBody>
  )
}
