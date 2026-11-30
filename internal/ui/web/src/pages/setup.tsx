import { Buildings, LockKey } from "@phosphor-icons/react"
import { useEffect, useState } from "react"
import { Link, useSearchParams } from "react-router"

import { ApiError, api } from "@/api/client"
import type { ConnectionKind, ConnectionTestResult, ConnectionView, ConnectionsPage } from "@/api/types"
import { ConnectDialog, type PastedKind } from "@/components/account/connections/connect-dialog"
import { agySummary, copy, personalHeadline } from "@/components/account/connections/model"
import { ConnectionRow, TestOutcome } from "@/components/account/connections/row"
import { TrustNotes, securityDocsUrl } from "@/components/account/connections/trust"
import { EvidenceHeadline, Row, Rows } from "@/components/evidence/frame"
import { ErrorState, PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { toast } from "@/components/optics/sonner"
import { useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import { GitHubAppCheck } from "@/components/github-owners"
import { githubLinkUrl, githubOutcome } from "@/lib/github-signin"
import { readCache, writeCache } from "@/lib/cache"
import { useApp } from "@/lib/store"

const path = "/api/connections"

/** The GitHub row's link: it signs in with GitHub again and comes back to this page. */
const githubConnectUrl = `${githubLinkUrl}&return=connections`

/** `compact` is the onboarding embed: it drops the headline and keeps every row folded, whatever the level of detail. */
export function ConnectionsPanel({ compact = false }: { compact?: boolean }) {
  const detailed = useDetailed() && !compact
  const [params, setParams] = useSearchParams()
  const [page, setPage] = useState<ConnectionsPage | null>(() => readCache<ConnectionsPage>(path))
  const [loadError, setLoadError] = useState<ApiError | null>(null)
  const [reloadGen, setReloadGen] = useState(0)
  const [editing, setEditing] = useState<PastedKind | null>(null)
  const [tests, setTests] = useState<Partial<Record<ConnectionKind, ConnectionTestResult[] | "testing">>>({})
  const returned = githubOutcome(params.get("github"))

  useEffect(() => {
    const ctl = new AbortController()
    api
      .get<ConnectionsPage>(path, ctl.signal)
      .then((next) => {
        if (ctl.signal.aborted) return
        writeCache(path, next)
        setPage(next)
        setLoadError(null)
        // What the person may start follows what they connected: keep the session's answer current.
        void api.session().then((s) => useApp.getState().setSession(s)).catch(() => undefined)
      })
      .catch((err: unknown) => {
        if (ctl.signal.aborted) return
        setLoadError(err instanceof ApiError ? err : new ApiError(0, "Could not load your connections."))
      })
    return () => ctl.abort()
  }, [reloadGen])

  if (!page && loadError) return <ErrorState error={loadError} onRetry={() => setReloadGen((n) => n + 1)} />
  if (!page) return <PageSkeleton rows={3} />
  const list = page.connections ?? []

  const pasted = editing ? list.find((c) => c.kind === editing) : undefined
  const test = async (kind: ConnectionKind) => {
    setTests((t) => ({ ...t, [kind]: "testing" }))
    try {
      const res = await api.post<{ results: ConnectionTestResult[] }>(`/api/connections/${kind}/test`)
      setTests((t) => ({ ...t, [kind]: res.results }))
    } catch (err) {
      setTests((t) => ({ ...t, [kind]: [{ field: kind, title: "Test", ok: false, verified: false, message: err instanceof Error ? err.message : "The test did not run." }] }))
    }
  }
  const dismissReturn = () => {
    const next = new URLSearchParams(params)
    next.delete("github")
    setParams(next, { replace: true })
  }

  const summaryOf = (c: ConnectionView): string => {
    if (c.kind === "github") {
      if (c.reconnect) return "Your GitHub sign-in expired. Sign in again so runs can write to your repositories."
      if (c.connected) return `Signed in${c.label ? ` as @${c.label}` : ""}. ${copy.github.connected}`
      if (!page.githubSignIn) return "GitHub sign-in is not set up on this factory. Ask the Operator."
    }
    if (c.kind === "agy" && c.connected) return agySummary(c)
    return c.connected ? copy[c.kind].connected : copy[c.kind].idle
  }

  const actionOf = (c: ConnectionView) => {
    const check = c.connected && !c.reconnect && (
      <Button type="button" variant="ghost" size="sm" disabled={tests[c.kind] === "testing"} onClick={() => void test(c.kind)} aria-label={`Test ${c.name} connection`}>
        Test
      </Button>
    )
    if (c.kind === "github") {
      if (!page.githubSignIn) return null
      return (
        <>
          {check}
          <Button render={<a href={githubConnectUrl} />} nativeButton={false} variant={c.connected && !c.reconnect ? "outline" : "default"} size="sm">
            {c.reconnect ? "Sign in again" : c.connected ? "Reconnect" : "Connect GitHub"}
          </Button>
        </>
      )
    }
    return (
      <>
        {check}
        <Button type="button" variant={c.connected ? "outline" : "default"} size="sm" disabled={!page.sealing} onClick={() => setEditing(c.kind as PastedKind)} aria-label={`${c.connected ? "Manage" : "Connect"} ${c.name}`}>
          {c.connected ? "Manage" : "Connect"}
        </Button>
      </>
    )
  }

  return (
    <div className="space-y-5">
      {!compact && <EvidenceHeadline {...personalHeadline(list)} />}
      {returned && (
        <Alert variant={returned.ok ? "default" : "destructive"} role={returned.ok ? "status" : "alert"}>
          <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
            <span>{returned.ok ? "GitHub is connected. Runs you start now use your own GitHub." : returned.message}</span>
            <Button type="button" variant="ghost" size="sm" onClick={dismissReturn}>
              Dismiss
            </Button>
          </AlertDescription>
        </Alert>
      )}
      {!page.sealing && (
        <Alert variant="destructive">
          <LockKey aria-hidden />
          <AlertTitle>Connections cannot be saved yet</AlertTitle>
          <AlertDescription>This factory has no key to seal them with. The Operator sets T12_PROJECT_ENV_KEY, then you can connect.</AlertDescription>
        </Alert>
      )}
      <Rows label="Your connections">
        {list.map((c) => (
          <ConnectionRow
            key={c.kind}
            connection={c}
            summary={summaryOf(c)}
            detailed={detailed}
            action={actionOf(c)}
            outcome={<TestOutcome results={Array.isArray(tests[c.kind]) ? (tests[c.kind] as ConnectionTestResult[]) : undefined} testing={tests[c.kind] === "testing"} />}
          />
        ))}
      </Rows>
      <GitHubAppCheck active={list.some((c) => c.kind === "github" && c.connected && !c.reconnect)} />
      {!compact &&
        (detailed ? (
          <TrustNotes />
        ) : (
          <p className="text-muted-foreground text-xs text-pretty">
            Credentials are sealed on the server, used only for runs you start, and removed the moment you disconnect.{" "}
            <a href={securityDocsUrl} target="_blank" rel="noopener noreferrer" className="text-foreground underline underline-offset-4">
              How connections are secured
            </a>
          </p>
        ))}
      {detailed && (
        <p className="text-muted-foreground text-xs text-pretty">
          {page.shared
            ? "The Operator lets runs fall back to the factory's own credentials when you have not connected yours."
            : "Runs use only your own connections. The factory's credentials are never lent to a run unless the Operator turns that on."}
        </p>
      )}
      {pasted && editing && (
        <ConnectDialog
          connection={pasted}
          kind={editing}
          onOpenChange={(open) => {
            if (!open) setEditing(null)
          }}
          onChanged={(notice) => {
            toast.success(notice)
            setTests({})
            setReloadGen((n) => n + 1)
          }}
        />
      )}
    </div>
  )
}

/** The next step after connecting. It is one row of the same card as the connections above, so it has the same padding. */
function TeamPrompt() {
  const home = useApp((s) => s.home)
  if (!home || (home.teams?.length ?? 0) > 0) return null
  return (
    <div className="mt-6">
      <Rows label="Next step">
        <Row icon={<Buildings className="size-5" aria-hidden />} trailing={
          <Button render={<Link to="/welcome/team" />} nativeButton={false} variant="outline" size="sm">
            Set up a team
          </Button>
        }>
          <h3 className="text-sm font-medium">Next: set up your team</h3>
          <p className="text-muted-foreground mt-0.5 text-sm text-pretty">
            A team keeps your projects and the people who work on them together. Name it, then invite people. You can skip this.
          </p>
        </Row>
      </Rows>
    </div>
  )
}

export function ConnectionsPageView() {
  useTopBarViewSwitch()
  return (
    <PageBody narrow>
      <PageHeader title="Your connections" description="Runs use your own accounts, so your work lands in your repositories and is billed to your keys." />
      <ConnectionsPanel />
      <TeamPrompt />
    </PageBody>
  )
}
