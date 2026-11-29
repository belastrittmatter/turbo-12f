import { GithubLogo, LinkSimple } from "@phosphor-icons/react"
import { useState, type FormEvent } from "react"

import { api } from "@/api/client"
import type { AccountSettingsPage } from "@/api/types"
import { SettingsGroup, SettingsRow, SettingsRows, StateWord } from "@/components/account/settings-group"
import { Confirm } from "@/components/confirm"
import { Button, buttonVariants } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { githubLinkUrl } from "@/lib/github-signin"
import { useApp } from "@/lib/store"

/** Runs a POST, reports the notice, refreshes the session and the page. Returns whether it worked. */
async function account(path: string, form: Record<string, string>, failure: string, after: () => Promise<void> | void): Promise<boolean> {
  try {
    const res = await api.post<{ notice?: string }>(path, form)
    if (res.notice) toast.success(res.notice)
    await after()
    return true
  } catch (err) {
    toast.error(err instanceof Error ? err.message : failure)
    return false
  }
}

function PasswordForm({ hasPassword, onSaved }: { hasPassword: boolean; onSaved: () => void }) {
  const [current, setCurrent] = useState("")
  const [password, setPassword] = useState("")
  const [confirm, setConfirm] = useState("")
  const [error, setError] = useState("")
  const [saving, setSaving] = useState(false)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (password !== confirm) {
      setError("The two passwords do not match.")
      return
    }
    setSaving(true)
    setError("")
    try {
      const body: Record<string, string> = { password }
      if (hasPassword) body.current = current
      const res = await api.post<{ notice: string }>("/api/account/password", body)
      toast.success(res.notice)
      onSaved()
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not save password.")
    } finally {
      setSaving(false)
    }
  }

  return (
    <form onSubmit={(e) => void submit(e)} className="grid max-w-sm gap-3">
      {hasPassword && (
        <div className="grid gap-1.5">
          <Label htmlFor="settings-current-password">Current password</Label>
          <Input id="settings-current-password" type="password" value={current} onChange={(e) => setCurrent(e.target.value)} required autoComplete="current-password" />
        </div>
      )}
      <div className="grid gap-1.5">
        <Label htmlFor="settings-new-password">New password (8+ characters)</Label>
        <Input id="settings-new-password" type="password" value={password} onChange={(e) => setPassword(e.target.value)} required minLength={8} autoComplete="new-password" />
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor="settings-confirm-password">Confirm password</Label>
        <Input id="settings-confirm-password" type="password" value={confirm} onChange={(e) => setConfirm(e.target.value)} required minLength={8} autoComplete="new-password" />
      </div>
      {error && (
        <p role="alert" className="text-danger text-sm">
          {error}
        </p>
      )}
      <div>
        <Button type="submit" size="sm" disabled={saving}>
          {saving ? "Saving…" : hasPassword ? "Update password" : "Save password"}
        </Button>
      </div>
    </form>
  )
}

/** How this person gets in: GitHub, password, Tailscale, and the other places they are signed in. */
export function SignInSettings({ d, refetch }: { d: AccountSettingsPage; refetch: () => void }) {
  const session = useApp((s) => s.session)
  const setSession = useApp((s) => s.setSession)
  const [changingPassword, setChangingPassword] = useState(false)
  const [busy, setBusy] = useState(false)

  if (!session?.signedIn) return null

  const refresh = async () => {
    setSession(await api.session())
    refetch()
  }
  const tailscale = async (form: Record<string, string>, failure: string) => {
    setBusy(true)
    const ok = await account("/api/account/tailscale", form, failure, refresh)
    setBusy(false)
    return ok
  }

  return (
    <SettingsGroup id="sign-in" title="Signing in" description="How you get into the factory, and where you are signed in now.">
      <SettingsRows label="Sign-in methods">
        {(d.githubEnabled || d.githubLogin) && (
          <SettingsRow
            title="GitHub"
            status={
              <StateWord on={Boolean(d.githubLogin)}>
                {d.githubLogin ? (
                  <>
                    Connected as <span className="font-mono">@{d.githubLogin}</span>
                  </>
                ) : (
                  "Not connected"
                )}
              </StateWord>
            }
            description={
              d.githubLogin
                ? "You can sign in with this GitHub account."
                : "Sign in with GitHub instead of an email link. The factory only reads your GitHub id and verified email addresses."
            }
            action={
              d.githubLogin ? (
                <Confirm
                  trigger={
                    <Button type="button" variant="outline" size="sm">
                      Disconnect GitHub
                    </Button>
                  }
                  title="Disconnect GitHub?"
                  description={`Remove @${d.githubLogin} from your account. You will no longer be able to sign in with it.`}
                  confirmLabel="Disconnect"
                  destructive
                  onConfirm={() => account("/api/account/github/disconnect", {}, "Could not disconnect GitHub.", refetch)}
                />
              ) : (
                <a href={githubLinkUrl} className={buttonVariants({ variant: "default", size: "sm" })}>
                  <GithubLogo aria-hidden /> Connect GitHub
                </a>
              )
            }
          />
        )}

        <SettingsRow
          title="Password"
          status={<StateWord on={session.hasPassword}>{session.hasPassword ? "Set" : "Not set"}</StateWord>}
          description={session.hasPassword ? "Used for email sign-in." : "Add one to sign in with your email address."}
          action={
            <Button type="button" variant="outline" size="sm" aria-expanded={changingPassword} onClick={() => setChangingPassword((v) => !v)}>
              {changingPassword ? "Cancel" : session.hasPassword ? "Change password" : "Set a password"}
            </Button>
          }
          below={
            changingPassword && (
              <PasswordForm
                hasPassword={session.hasPassword}
                onSaved={() => {
                  setChangingPassword(false)
                  void refresh()
                }}
              />
            )
          }
        />

        <SettingsRow
          title="Tailscale"
          status={<StateWord on={Boolean(session.tailscale)}>{session.tailscale ? "Linked" : "Not linked"}</StateWord>}
          description={
            session.tailscale ? (
              <>
                Signs you in automatically as <span className="text-foreground font-mono">{session.tailscale}</span> over Tailscale Serve.
              </>
            ) : session.currentTailscale ? (
              <>
                Tailscale knows you as <span className="text-foreground font-mono">{session.currentTailscale}</span>. Link it to sign in automatically.
              </>
            ) : (
              "Open the factory through Tailscale Serve to link it, or ask an Operator to link it from your team's people page."
            )
          }
          action={
            <>
              {session.currentTailscale && session.currentTailscale !== session.tailscale && (
                <Button type="button" variant="outline" size="sm" disabled={busy} onClick={() => void tailscale({}, "Could not link Tailscale login.")}>
                  <LinkSimple aria-hidden /> Link {session.currentTailscale}
                </Button>
              )}
              {session.tailscale && (
                <Confirm
                  trigger={
                    <Button type="button" variant="outline" size="sm" disabled={busy}>
                      Unlink Tailscale
                    </Button>
                  }
                  title="Unlink Tailscale login?"
                  description={`Remove ${session.tailscale} from automatic Tailscale Serve sign-in for your account.`}
                  confirmLabel="Unlink"
                  destructive
                  onConfirm={() => tailscale({ unlink: "1" }, "Could not unlink Tailscale login.")}
                />
              )}
            </>
          }
        />

        <SettingsRow
          title="Other devices"
          description={
            d.otherSessions === 0
              ? "You are signed in on this device only."
              : `You are also signed in on ${d.otherSessions} other ${d.otherSessions === 1 ? "session" : "sessions"}. Sign them out if you do not recognize them.`
          }
          action={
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
              onConfirm={() => account("/api/account/sessions/revoke", {}, "Could not sign out other sessions.", refetch)}
            />
          }
        />
      </SettingsRows>
    </SettingsGroup>
  )
}
