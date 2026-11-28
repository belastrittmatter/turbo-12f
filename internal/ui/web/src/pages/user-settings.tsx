import { Desktop, Eye, Key, LinkSimple, Moon, Palette, PlugsConnected, ShieldCheck, Sun, UserCircle, UsersThree } from "@phosphor-icons/react"
import { useState, type FormEvent } from "react"
import { Link, useSearchParams } from "react-router"

import { api } from "@/api/client"
import { Confirm } from "@/components/confirm"
import { PageBody, PageHeader } from "@/components/page"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { ProfileWizard } from "@/pages/profile"
import { useApp } from "@/lib/store"
import type { ThemePref } from "@/lib/theme"
import { cn } from "@/lib/utils"

type SettingsTab = "account" | "appearance" | "security" | "observer"

const themeChoices: { value: ThemePref; label: string; description: string; icon: typeof Sun }[] = [
  { value: "light", label: "Light", description: "Bright background with dark text.", icon: Sun },
  { value: "dark", label: "Dark", description: "Low-glare dark workspace.", icon: Moon },
  { value: "system", label: "System", description: "Follow your operating system theme automatically.", icon: Desktop },
]

function SecurityPanel() {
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
      return true
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not unlink Tailscale login.")
      return false
    } finally {
      setLinkingTs(false)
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
                No Tailscale login linked. Open the factory through Tailscale Serve or ask an Operator on People & teams to link your handle.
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
    </div>
  )
}

export function UserSettingsPageView() {
  const session = useApp((s) => s.session)
  const themePref = useApp((s) => s.themePref)
  const setThemePref = useApp((s) => s.setThemePref)
  const [params, setParams] = useSearchParams()

  const raw = params.get("tab")
  const tab: SettingsTab =
    raw === "appearance" || raw === "security" || raw === "observer" ? raw : "account"

  const selectTab = (next: SettingsTab) => {
    const nextParams = new URLSearchParams(params)
    if (next === "account") nextParams.delete("tab")
    else nextParams.set("tab", next)
    setParams(nextParams, { replace: true })
  }

  if (!session?.signedIn) return null

  return (
    <PageBody>
      <PageHeader
        title="Settings"
        description="Manage your account, workspace appearance, sign-in security, and Observer profile."
      />

      <div role="tablist" aria-label="User settings sections" className="mb-6 flex flex-wrap gap-2 border-b pb-3">
        {[
          { id: "account" as const, label: "Account", icon: UserCircle },
          { id: "appearance" as const, label: "Appearance", icon: Palette },
          { id: "security" as const, label: "Security & sign-in", icon: Key },
          { id: "observer" as const, label: "Observer profile", icon: Eye },
        ].map((item) => {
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

      {tab === "account" && (
        <div className="grid max-w-3xl gap-5">
          <Card className="p-5">
            <h2 className="mb-3 text-sm font-semibold">Profile summary</h2>
            <dl className="grid gap-3 text-sm sm:grid-cols-2">
              <div>
                <dt className="text-muted-foreground text-xs">Email</dt>
                <dd className="mt-0.5 font-medium">{session.email}</dd>
              </div>
              <div>
                <dt className="text-muted-foreground text-xs">Workspace role</dt>
                <dd className="mt-0.5">
                  <Badge variant={session.operator ? "default" : "secondary"} className="gap-1">
                    {session.operator && <ShieldCheck className="size-3" aria-hidden />}
                    {session.operator ? "Operator" : "Member"}
                  </Badge>
                </dd>
              </div>
              <div>
                <dt className="text-muted-foreground text-xs">Display name</dt>
                <dd className="mt-0.5">{session.displayName || "Not set yet"}</dd>
              </div>
              <div>
                <dt className="text-muted-foreground text-xs">Tailscale</dt>
                <dd className="mt-0.5 font-mono text-xs">{session.tailscale || "Not linked"}</dd>
              </div>
            </dl>
          </Card>

          {session.operator && (
            <Card className="p-5">
              <h2 className="mb-1 text-sm font-semibold">Operator tools</h2>
              <p className="text-muted-foreground mb-4 text-xs">
                Manage connected AI harnesses and workspace team access.
              </p>
              <div className="flex flex-wrap gap-2">
                <Button render={<Link to="/connections" />} variant="outline" size="sm">
                  <PlugsConnected aria-hidden /> Connections
                </Button>
                <Button render={<Link to="/access" />} variant="outline" size="sm">
                  <UsersThree aria-hidden /> People & teams
                </Button>
                <Button render={<Link to="/observer" />} variant="outline" size="sm">
                  <Eye aria-hidden /> Observer console
                </Button>
              </div>
            </Card>
          )}
        </div>
      )}

      {tab === "appearance" && (
        <div className="grid max-w-3xl gap-4">
          <Card className="p-5">
            <h2 className="mb-1 text-sm font-semibold">Theme</h2>
            <p className="text-muted-foreground mb-4 text-xs">Choose how the factory interface looks on this browser.</p>
            <div className="grid gap-3 sm:grid-cols-3">
              {themeChoices.map((choice) => {
                const Glyph = choice.icon
                const active = themePref === choice.value
                return (
                  <button
                    key={choice.value}
                    type="button"
                    aria-pressed={active}
                    onClick={() => setThemePref(choice.value)}
                    className={cn(
                      "focus-visible:ring-ring/50 flex flex-col items-start gap-2 rounded-xl border p-4 text-left transition-colors outline-none focus-visible:ring-2",
                      active ? "border-primary bg-primary/5" : "hover:bg-accent/50",
                    )}
                  >
                    <div className="flex w-full items-center justify-between">
                      <Glyph className="size-4" aria-hidden />
                      {active && <Badge variant="secondary">Active</Badge>}
                    </div>
                    <div>
                      <div className="text-sm font-medium">{choice.label}</div>
                      <p className="text-muted-foreground mt-0.5 text-xs">{choice.description}</p>
                    </div>
                  </button>
                )
              })}
            </div>
          </Card>
        </div>
      )}

      {tab === "security" && <SecurityPanel />}

      {tab === "observer" && (
        <div className="max-w-3xl">
          <ProfileWizard mode="settings" />
        </div>
      )}
    </PageBody>
  )
}
