import { ArrowSquareOut, X } from "@phosphor-icons/react"
import { useState, type ReactNode, type SyntheticEvent } from "react"

import { api, ApiError } from "@/api/client"
import type { ConnectionView } from "@/api/types"
import { cloudflareProblem } from "@/components/account/connections/model"
import { SecurityNote } from "@/components/account/connections/trust"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { Dialog, DialogClose, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"

export type DeployProvider = "cloudflare" | "vercel"

type Draft = { token: string; account: string; team: string }
const empty: Draft = { token: "", account: "", team: "" }

function Link({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a href={href} target="_blank" rel="noopener noreferrer" className="text-foreground inline-flex items-center gap-1 underline underline-offset-4">
      {children} <ArrowSquareOut className="size-3" aria-hidden />
    </a>
  )
}

/** The guide: what the factory cannot do for the person, and the three steps that are theirs, with the links and the least a token needs. */
function Guide({ provider }: { provider: DeployProvider }) {
  const cloudflare = provider === "cloudflare"
  const name = cloudflare ? "Cloudflare" : "Vercel"
  return (
    <div className="grid gap-2 rounded-md border px-3 py-2.5">
      <p className="text-xs text-pretty">
        The factory cannot open a {name} account for you: {name} emails you a code and asks you to accept its terms, and only you can do both. Make the account and a token yourself, then paste the token
        here.
      </p>
      <ol className="text-muted-foreground list-decimal space-y-1 pl-4 text-xs">
        <li>
          {cloudflare ? <Link href="https://dash.cloudflare.com/sign-up">Create a Cloudflare account</Link> : <Link href="https://vercel.com/signup">Create a Vercel account</Link>}, or sign in to the one you have.
        </li>
        {cloudflare ? (
          <>
            <li>
              <Link href="https://dash.cloudflare.com/profile/api-tokens">Create a custom API token</Link> with only these permissions: Account · Workers Scripts · Edit, Account · D1 · Edit and Account · Account
              Settings · Read.
            </li>
            <li>Copy your account id from the right-hand side of the Workers &amp; Pages page, and paste both below.</li>
          </>
        ) : (
          <>
            <li>
              <Link href="https://vercel.com/account/tokens">Create a token</Link> and scope it to your team, so it reaches nothing else.
            </li>
            <li>Paste it below, with the team's short name from its address (vercel.com/your-team) if you deploy to a team.</li>
          </>
        )}
      </ol>
    </div>
  )
}

/**
 * Connect a hosting account the release's production step deploys to. Only the token (and the account id or team) is
 * asked for. It is sealed on the server and never shown again, so changing one thing means pasting the token again
 * only when there is none yet.
 */
export function DeployDialog({ connection, provider, onOpenChange, onChanged }: { connection: ConnectionView; provider: DeployProvider; onOpenChange: (open: boolean) => void; onChanged: (notice: string) => void }) {
  const [draft, setDraft] = useState<Draft>(empty)
  const [working, setWorking] = useState(false)
  const [error, setError] = useState("")
  const holds = connection.provides ?? []
  const cloudflare = provider === "cloudflare"
  const name = connection.name
  const set = (patch: Partial<Draft>) => setDraft((d) => ({ ...d, ...patch }))

  const close = (next: boolean) => {
    if (working) return
    if (!next) {
      setDraft(empty)
      setError("")
    }
    onOpenChange(next)
  }

  const run = async (path: string, body: Record<string, string>, closeAfter: boolean) => {
    setWorking(true)
    setError("")
    try {
      const res = await api.post<{ notice?: string }>(path, body)
      setDraft(empty)
      onChanged(res.notice ?? `${name} is connected.`)
      if (closeAfter) onOpenChange(false)
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "That did not save. Try again.")
    } finally {
      setWorking(false)
    }
  }

  const submit = (e: SyntheticEvent<HTMLFormElement>) => {
    e.preventDefault()
    const body: Record<string, string> = {}
    if (cloudflare) {
      const problem = cloudflareProblem(draft.token, draft.account, connection.connected)
      if (problem) {
        setError(problem)
        return
      }
      if (draft.token.trim()) body.cloudflareToken = draft.token
      if (draft.account.trim()) body.cloudflareAccount = draft.account.trim()
    } else {
      if (!connection.connected && !draft.token.trim()) {
        setError("Paste your Vercel token first.")
        return
      }
      if (draft.token.trim()) body.vercelToken = draft.token
      if (draft.team.trim()) body.vercelTeam = draft.team.trim()
    }
    if (Object.keys(body).length === 0) {
      setError("Change something first.")
      return
    }
    void run(`/api/connections/${provider}`, body, true)
  }

  return (
    <Dialog open onOpenChange={close}>
      <DialogPopup containerClassName="max-w-xl gap-5">
        <form onSubmit={submit} className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-4" autoComplete="off">
          <DialogHeader>
            <DialogTitle>{connection.connected ? `Manage your ${name} connection` : `Connect ${name}`}</DialogTitle>
          </DialogHeader>

          <div className="grid max-h-[calc(100dvh-16rem)] min-w-0 grid-cols-[minmax(0,1fr)] gap-4 overflow-y-auto pr-1">
            <Guide provider={provider} />
            <SecurityNote />

            {connection.connected && holds.length > 0 && (
              <div className="grid gap-1.5">
                <span className="text-sm font-medium">Connected now</span>
                <ul className="flex flex-wrap gap-2" aria-label="What is connected">
                  {holds.map((p) => (
                    <li key={p.field} className="bg-muted/50 inline-flex items-center gap-1 rounded-full border py-0.5 pr-1 pl-3 text-xs">
                      {p.title}
                      {p.field === "vercel_team" && (
                        <Button type="button" variant="ghost" size="icon-sm" disabled={working} aria-label={`Remove ${p.title}`} onClick={() => void run(`/api/connections/${provider}/remove`, { part: p.field }, false)}>
                          <X className="size-3" aria-hidden />
                        </Button>
                      )}
                    </li>
                  ))}
                </ul>
              </div>
            )}

            <div className="grid gap-1.5">
              <Label htmlFor={`connection-${provider}-token`}>{cloudflare ? "Cloudflare API token" : "Vercel token"}</Label>
              <Input
                id={`connection-${provider}-token`}
                type="password"
                value={draft.token}
                onChange={(e) => set({ token: e.target.value })}
                autoComplete="off"
                spellCheck={false}
                placeholder={connection.connected ? "Leave empty to keep the one you saved" : "Paste the token"}
              />
            </div>
            {cloudflare ? (
              <div className="grid gap-1.5">
                <Label htmlFor="connection-cloudflare-account">Account id</Label>
                <Input
                  id="connection-cloudflare-account"
                  value={draft.account}
                  onChange={(e) => set({ account: e.target.value })}
                  autoComplete="off"
                  spellCheck={false}
                  autoCapitalize="none"
                  placeholder={connection.connected ? "Leave empty to keep the one you saved" : "32 letters and digits"}
                  className="font-mono"
                />
              </div>
            ) : (
              <div className="grid gap-1.5">
                <Label htmlFor="connection-vercel-team">Team (optional)</Label>
                <Input id="connection-vercel-team" value={draft.team} onChange={(e) => set({ team: e.target.value })} autoComplete="off" spellCheck={false} autoCapitalize="none" placeholder="your-team" />
                <p className="text-muted-foreground text-xs text-pretty">Empty deploys to your personal account.</p>
              </div>
            )}
          </div>
          {error && (
            <Alert variant="destructive">
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}
          <DialogFooter>
            {connection.connected && (
              <Button type="button" variant="ghost" className="text-danger sm:mr-auto" disabled={working} onClick={() => void run(`/api/connections/${provider}/remove`, {}, true)}>
                Disconnect {name}
              </Button>
            )}
            <DialogClose render={<Button type="button" variant="outline" disabled={working} />}>Cancel</DialogClose>
            <Button type="submit" disabled={working}>
              {working ? "Sealing…" : connection.connected ? "Save changes" : "Connect"}
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  )
}
