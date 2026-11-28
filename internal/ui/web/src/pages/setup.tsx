import {
  ArrowClockwise,
  ArrowSquareOut,
  CaretDown,
  CaretRight,
  CheckCircle,
  CloudCheck,
  GithubLogo,
  Key,
  PlugsConnected,
  ShieldSlash,
  Sparkle,
  TerminalWindow,
  WarningCircle,
  X,
} from "@phosphor-icons/react"
import { useEffect, useState, type FormEvent, type ReactNode } from "react"
import { Link } from "react-router"

import { ApiError, api } from "@/api/client"
import type { SetupFlow, SetupStatus, SetupTestResult } from "@/api/types"
import { ErrorState, PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { CopyButton } from "@/components/ui-kit"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { readCache, writeCache } from "@/lib/cache"
import { useApp } from "@/lib/store"
import { cn } from "@/lib/utils"

type AuthTab = "oauth" | "api_key"
type ProviderName = "github" | "agy" | "omp" | "claude"

function StatusBadge({ connected, pending, label }: { connected: boolean; pending: boolean; label?: string }) {
  if (pending) {
    return <Badge variant="secondary">Waiting for sign-in</Badge>
  }
  if (connected) {
    return (
      <Badge variant="default" className="gap-1">
        <CheckCircle className="size-3" weight="fill" aria-hidden />
        {label || "Connected"}
      </Badge>
    )
  }
  return <Badge variant="outline">Not connected</Badge>
}

function CommandCopyBar({ command, className }: { command?: string; className?: string }) {
  if (!command) return null
  return (
    <div className={cn("flex items-center justify-between gap-2 rounded-md border px-2 py-1 font-mono text-[0.75rem]", className)}>
      <span className="min-w-0 truncate">{command}</span>
      <CopyButton text={command} label="Copy sign-in command" />
    </div>
  )
}

function FlowNotice({ flow, onCancel }: { flow?: SetupFlow; onCancel: () => void }) {
  if (!flow || flow.state === "idle") return null
  if (flow.state === "pending") {
    return (
      <Alert>
        <TerminalWindow aria-hidden />
        <AlertTitle>Complete sign-in</AlertTitle>
        <AlertDescription className="grid gap-2">
          {flow.message && <p className="text-pretty">{flow.message}</p>}
          {flow.userCode && (
            <div className="bg-muted/60 flex items-center justify-between gap-2 rounded-md border px-2.5 py-1.5">
              <span className="font-mono text-sm font-semibold tracking-wider">{flow.userCode}</span>
              <CopyButton text={flow.userCode} label="Copy GitHub device code" />
            </div>
          )}
          {flow.verificationUrl && (
            <a
              href={flow.verificationUrl}
              target="_blank"
              rel="noopener noreferrer"
              className="text-foreground inline-flex w-fit items-center gap-1 text-xs font-medium underline underline-offset-4"
            >
              Open verification page <ArrowSquareOut className="size-3.5" aria-hidden />
            </a>
          )}
          <CommandCopyBar command={flow.command} className="bg-muted/40" />
          <div>
            <Button type="button" variant="ghost" size="sm" onClick={onCancel}>
              <X aria-hidden /> Cancel sign-in
            </Button>
          </div>
        </AlertDescription>
      </Alert>
    )
  }
  if (flow.state === "expired" || flow.state === "failed") {
    return (
      <Alert variant="destructive">
        <WarningCircle aria-hidden />
        <AlertTitle>{flow.state === "expired" ? "Sign-in expired" : "Sign-in did not finish"}</AlertTitle>
        <AlertDescription className="grid gap-2">
          <p className="text-pretty">{flow.error || "Sign-in did not finish. Try again."}</p>
          <CommandCopyBar command={flow.command} className="bg-background/60" />
        </AlertDescription>
      </Alert>
    )
  }
  return null
}

function TestFeedback({ result }: { result?: SetupTestResult }) {
  if (!result) return null
  if (result.ok) {
    return (
      <p className="text-success flex items-center gap-1.5 text-xs">
        <CheckCircle className="size-3.5 shrink-0" weight="fill" aria-hidden />
        <span>{result.message || "Connection verified."}</span>
      </p>
    )
  }
  return (
    <p role="alert" className="text-danger flex items-start gap-1.5 text-xs text-pretty">
      <WarningCircle className="mt-0.5 size-3.5 shrink-0" aria-hidden />
      <span>{result.error || "Connection check failed."}</span>
    </p>
  )
}

function ModeSwitcher({
  label,
  value,
  onChange,
  oauthLabel,
  apiKeyLabel,
}: {
  label: string
  value: AuthTab
  onChange: (next: AuthTab) => void
  oauthLabel: string
  apiKeyLabel: string
}) {
  return (
    <div role="group" aria-label={label} className="bg-muted/60 grid grid-cols-2 rounded-lg border p-0.5">
      <button
        type="button"
        aria-pressed={value === "oauth"}
        onClick={() => onChange("oauth")}
        className={cn(
          "rounded-md px-2.5 py-1.5 text-xs font-medium transition-colors",
          value === "oauth" ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground",
        )}
      >
        {oauthLabel}
      </button>
      <button
        type="button"
        aria-pressed={value === "api_key"}
        onClick={() => onChange("api_key")}
        className={cn(
          "rounded-md px-2.5 py-1.5 text-xs font-medium transition-colors",
          value === "api_key" ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground",
        )}
      >
        {apiKeyLabel}
      </button>
    </div>
  )
}

function AIProviderCard({
  provider,
  title,
  subtitle,
  icon,
  connected,
  statusLabel,
  installed,
  mode,
  oauthPresent,
  apiKeySet,
  apiKeyMask,
  error,
  flow,
  tab,
  onTabChange,
  oauthLabel,
  apiKeyLabel,
  oauthDescription,
  oauthMeta,
  switchOAuthLabel,
  startOAuthLabel,
  reconnectOAuthLabel,
  keyInputId,
  keyInputLabel,
  keyPlaceholder,
  keyValue,
  onKeyChange,
  extraFields,
  onStartOAuth,
  onCancelOAuth,
  onSwitchOAuth,
  onSaveKey,
  onTest,
  testing,
  disabled,
  testResult,
}: {
  provider: "agy" | "claude"
  title: string
  subtitle: string
  icon: ReactNode
  connected: boolean
  statusLabel?: string
  installed: boolean
  mode: string
  oauthPresent: boolean
  apiKeySet: boolean
  apiKeyMask?: string
  error?: string
  flow?: SetupFlow
  tab: AuthTab
  onTabChange: (next: AuthTab) => void
  oauthLabel: string
  apiKeyLabel: string
  oauthDescription: string
  oauthMeta?: ReactNode
  switchOAuthLabel: string
  startOAuthLabel: string
  reconnectOAuthLabel: string
  keyInputId: string
  keyInputLabel: string
  keyPlaceholder: string
  keyValue: string
  onKeyChange: (next: string) => void
  extraFields?: ReactNode
  onStartOAuth: () => void
  onCancelOAuth: () => void
  onSwitchOAuth: () => void
  onSaveKey: (e: FormEvent) => void
  onTest: () => void
  testing: boolean
  disabled: boolean
  testResult?: SetupTestResult
}) {
  return (
    <Card className="flex flex-col justify-between gap-4 p-5">
      <div className="space-y-3">
        <div className="flex items-start justify-between gap-2">
          <div className="flex items-center gap-2">
            {icon}
            <div>
              <h3 className="text-base font-semibold">{title}</h3>
              <p className="text-muted-foreground text-xs">{subtitle}</p>
            </div>
          </div>
          <StatusBadge connected={connected} pending={flow?.state === "pending"} label={statusLabel} />
        </div>

        <ModeSwitcher label={`${title} authentication mode`} value={tab} onChange={onTabChange} oauthLabel={oauthLabel} apiKeyLabel={apiKeyLabel} />

        {tab === "oauth" ? (
          <div className="space-y-2.5 text-xs">
            <p className="text-muted-foreground text-pretty">{oauthDescription}</p>
            {oauthMeta}
            {mode === "api_key" && (
              <Button type="button" size="sm" variant="secondary" disabled={disabled} onClick={onSwitchOAuth}>
                {switchOAuthLabel}
              </Button>
            )}
            <FlowNotice flow={flow} onCancel={onCancelOAuth} />
          </div>
        ) : (
          <form onSubmit={onSaveKey} className="grid gap-2.5">
            {apiKeySet && (
              <div className="flex items-center gap-1.5 text-xs">
                <Key className="size-3.5" aria-hidden />
                <span>Configured key:</span>
                <Badge variant="secondary" className="font-mono">
                  {apiKeyMask || "••••"}
                </Badge>
              </div>
            )}
            <div className="grid gap-1">
              <Label htmlFor={keyInputId}>{keyInputLabel}</Label>
              <Input
                id={keyInputId}
                type="password"
                autoComplete="off"
                value={keyValue}
                onChange={(e) => onKeyChange(e.target.value)}
                placeholder={apiKeySet ? "Enter new key to replace saved key" : keyPlaceholder}
                required
              />
            </div>
            {extraFields}
            <div>
              <Button type="submit" size="sm" disabled={disabled}>
                Save API key
              </Button>
            </div>
          </form>
        )}

        {error && <p className="text-muted-foreground text-xs text-pretty">{error}</p>}
        <TestFeedback result={testResult} />
      </div>

      <div className="flex flex-wrap items-center gap-2 border-t pt-3">
        {tab === "oauth" && (
          <Button type="button" size="sm" disabled={!installed || disabled} onClick={onStartOAuth}>
            {flow?.state === "expired" || flow?.state === "failed"
              ? "Retry sign-in"
              : oauthPresent
                ? reconnectOAuthLabel
                : startOAuthLabel}
          </Button>
        )}
        <Button type="button" size="sm" variant="outline" disabled={disabled} onClick={onTest} aria-label={`Test ${provider} connection`}>
          <ArrowClockwise className={cn(testing && "animate-spin")} aria-hidden />
          Test connection
        </Button>
      </div>
    </Card>
  )
}

function SummaryRow({ label, value, mono = false }: { label: string; value: ReactNode; mono?: boolean }) {
  return (
    <div className="flex items-center justify-between gap-3 border-b py-1.5 text-xs last:border-0">
      <span className="text-muted-foreground shrink-0">{label}</span>
      <span className={cn("min-w-0 truncate text-right font-medium", mono && "font-mono text-[0.6875rem]")}>{value}</span>
    </div>
  )
}

export function ConnectionsPanel({ compact = false }: { compact?: boolean }) {
  const [status, setStatus] = useState<SetupStatus | null>(() => readCache<SetupStatus>("/api/setup/status"))
  const [loadError, setLoadError] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState<string | null>(null)
  const [agyTabDraft, setAgyTabDraft] = useState<AuthTab | null>(null)
  const [claudeTabDraft, setClaudeTabDraft] = useState<AuthTab | null>(null)
  const [agyKey, setAgyKey] = useState("")
  const [agyBaseURLDraft, setAgyBaseURLDraft] = useState<string | null>(null)
  const [claudeKey, setClaudeKey] = useState("")
  const [tests, setTests] = useState<Partial<Record<ProviderName, SetupTestResult>>>({})
  const [checklistOpen, setChecklistOpen] = useState(false)
  const [reloadGen, setReloadGen] = useState(0)

  useEffect(() => {
    const ctl = new AbortController()
    api
      .get<SetupStatus>("/api/setup/status", ctl.signal)
      .then((next) => {
        if (ctl.signal.aborted) return
        writeCache("/api/setup/status", next)
        setStatus(next)
        setLoadError(null)
      })
      .catch((err: unknown) => {
        if (ctl.signal.aborted) return
        setLoadError(err instanceof ApiError ? err : new ApiError(0, "Could not load connections."))
      })
    return () => ctl.abort()
  }, [reloadGen])

  const anyPending =
    status?.github.flow?.state === "pending" ||
    status?.agy.flow?.state === "pending" ||
    status?.omp.flow?.state === "pending" ||
    status?.claude.flow?.state === "pending"

  useEffect(() => {
    if (!anyPending) return
    const timer = window.setInterval(() => {
      setReloadGen((n) => n + 1)
    }, 1500)
    return () => window.clearInterval(timer)
  }, [anyPending])

  const runAction = async (key: string, path: string, form: Record<string, string> = {}, okMsg?: string) => {
    setBusy(key)
    try {
      const res = await api.post<{ status?: SetupStatus; notice?: string }>(path, form)
      if (res.status) {
        writeCache("/api/setup/status", res.status)
        setStatus(res.status)
      } else {
        setReloadGen((n) => n + 1)
      }
      if (okMsg || res.notice) {
        toast.success(okMsg || res.notice || "Updated.")
      }
      return true
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Action failed.")
      return false
    } finally {
      setBusy(null)
    }
  }

  const runTest = async (provider: ProviderName, silent = false) => {
    if (!silent) setBusy(`test:${provider}`)
    try {
      const res = await api.post<{ result: SetupTestResult; status?: SetupStatus }>("/api/setup/test", { provider })
      setTests((prev) => ({ ...prev, [provider]: res.result }))
      if (res.status) {
        writeCache("/api/setup/status", res.status)
        setStatus(res.status)
      }
      if (!silent) {
        if (res.result.ok) {
          toast.success(res.result.message || `${provider} connection verified.`)
        } else {
          toast.error(res.result.error || `${provider} connection failed.`)
        }
      }
      return res.result.ok
    } catch (err) {
      const message = err instanceof Error ? err.message : "Connection check failed."
      setTests((prev) => ({ ...prev, [provider]: { provider, ok: false, error: message } }))
      if (!silent) toast.error(message)
      return false
    } finally {
      if (!silent) setBusy(null)
    }
  }

  const runAllTests = async () => {
    if (!status) return
    setBusy("test:all")
    try {
      const targets: ProviderName[] = ["github", "agy", ...(status.claude.connected ? (["claude"] as const) : [])]
      const results = await Promise.all(targets.map((p) => runTest(p, true)))
      const passed = results.filter(Boolean).length
      if (passed === targets.length) {
        toast.success(`All ${passed} connection checks passed.`)
      } else {
        toast.error(`${passed} of ${targets.length} connection checks passed.`)
      }
    } finally {
      setBusy(null)
    }
  }

  if (!status && loadError) {
    return <ErrorState error={loadError} onRetry={() => setReloadGen((n) => n + 1)} />
  }
  if (!status) {
    return <PageSkeleton rows={3} />
  }

  const agyTab: AuthTab = agyTabDraft ?? (status.agy.mode === "api_key" ? "api_key" : "oauth")
  const claudeTab: AuthTab = claudeTabDraft ?? (status.claude.mode === "api_key" ? "api_key" : "oauth")
  const agyBaseURL = agyBaseURLDraft ?? status.agy.baseUrl ?? ""

  if (status.cloud?.enabled) {
    const cloud = status.cloud
    const owner = cloud.githubOwner || status.github.login || "huyhuyhuy8s"
    const oauthRefreshCmd = `./scripts/cloud-setup.sh --agy-oauth ${owner}`
    const checklist = [
      { label: "GitHub Token (GITHUB_TOKEN / T12_GH_TOKEN)", ready: status.github.connected },
      { label: `SSoT State Repo (${cloud.stateRepo || "unset"} · ${cloud.stateBranch || "main"})`, ready: Boolean(cloud.stateRepo) },
      { label: `Actions Worker (${cloud.workflowRepo || "unset"} · ${cloud.workflowFile || "t12-worker.yml"})`, ready: cloud.workerReady },
      { label: `agy OAuth / Key (${status.agy.mode === "oauth" ? "AGY_OAUTH_TOKEN_B64" : status.agy.mode})`, ready: status.agy.connected },
    ]
    const readyCount = checklist.filter((c) => c.ready).length
    const allReady = !status.needsSetup && readyCount === checklist.length

    return (
      <div className="space-y-6">
        <Card className={cn("p-4 sm:p-5", allReady ? "border-emerald-500/30 bg-emerald-500/[0.03]" : "border-amber-500/40 bg-amber-500/[0.04]")}>
          <div className="flex flex-wrap items-center justify-between gap-4">
            <div className="flex min-w-0 items-start gap-3">
              <div className={cn("grid size-10 shrink-0 place-items-center rounded-xl border", allReady ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400" : "border-amber-500/30 bg-amber-500/10 text-amber-600 dark:text-amber-400")}>
                <CloudCheck className="size-5" aria-hidden />
              </div>
              <div className="min-w-0 space-y-1">
                <div className="flex flex-wrap items-center gap-2">
                  <h2 className="text-sm font-semibold">
                    {status.needsSetup ? "Finish cloud setup to unlock the factory" : "Cloud factory ready"}
                  </h2>
                  <Badge variant={allReady ? "default" : "secondary"}>
                    {readyCount}/{checklist.length} checks ready
                  </Badge>
                </div>
                <p className="text-muted-foreground text-xs text-pretty">
                  Serverless UI with GitHub SSoT (<span className="font-mono">{cloud.stateRepo || "state repo"}</span>) and GitHub Actions workers.
                </p>
              </div>
            </div>
            <Button type="button" size="sm" variant="outline" disabled={busy !== null} onClick={() => void runAllTests()}>
              <ArrowClockwise className={cn(busy === "test:all" && "animate-spin")} aria-hidden />
              Test all connections
            </Button>
          </div>
        </Card>

        <section aria-label="Infrastructure and source of truth" className="space-y-3">
          <div className="flex items-center justify-between gap-2">
            <div>
              <h3 className="text-sm font-semibold">Infrastructure &amp; Source of Truth</h3>
              <p className="text-muted-foreground text-xs">GitHub repository access, state storage, and worker dispatch runtime.</p>
            </div>
          </div>

          <div className={cn("grid gap-4", compact ? "lg:grid-cols-2" : "md:grid-cols-2")}>
            <Card className="flex flex-col justify-between gap-4 p-5">
              <div className="space-y-3">
                <div className="flex items-start justify-between gap-2">
                  <div className="flex items-center gap-2.5">
                    <GithubLogo className="size-5 shrink-0" aria-hidden />
                    <div>
                      <h4 className="text-base font-semibold">GitHub &amp; State SSoT</h4>
                      <p className="text-muted-foreground text-xs">Repositories, state commits, and issue tracking</p>
                    </div>
                  </div>
                  <StatusBadge connected={status.github.connected} pending={false} />
                </div>
                {status.github.connected ? (
                  <div className="bg-muted/30 rounded-lg border px-3 py-1">
                    <SummaryRow label="Account" value={`@${status.github.login}`} mono />
                    <SummaryRow label="Default owner" value={owner} mono />
                    <SummaryRow
                      label="Accessible repos"
                      value={`${status.github.repoCount ?? 0}${status.github.repoCountTruncated ? "+" : ""}`}
                    />
                    <SummaryRow label="SSoT repo" value={`${cloud.stateRepo} (${cloud.stateBranch || "main"})`} mono />
                  </div>
                ) : (
                  <p className="text-muted-foreground text-xs text-pretty">
                    {status.github.error || "Set GITHUB_TOKEN in Vercel environment variables with repo and workflow scopes."}
                  </p>
                )}
                <TestFeedback result={tests.github} />
              </div>
              <div className="flex flex-wrap items-center gap-2 border-t pt-3">
                <Button type="button" size="sm" variant="outline" disabled={busy !== null} onClick={() => void runTest("github")} aria-label="Test github connection">
                  <ArrowClockwise className={cn(busy === "test:github" && "animate-spin")} aria-hidden />
                  Test connection
                </Button>
              </div>
            </Card>

            <Card className="flex flex-col justify-between gap-4 p-5">
              <div className="space-y-3">
                <div className="flex items-start justify-between gap-2">
                  <div className="flex items-center gap-2.5">
                    <TerminalWindow className="size-5 shrink-0" aria-hidden />
                    <div>
                      <h4 className="text-base font-semibold">Cloud Worker Runtime</h4>
                      <p className="text-muted-foreground text-xs">GitHub Actions execution &amp; environment health</p>
                    </div>
                  </div>
                  <StatusBadge connected={cloud.workerReady} pending={false} label={cloud.workerReady ? "Ready" : "Incomplete"} />
                </div>
                <div className="bg-muted/30 rounded-lg border px-3 py-1">
                  <SummaryRow label="Workflow" value={`${cloud.workflowRepo}/${cloud.workflowFile}`} mono />
                  <SummaryRow label="Ask routing" value={cloud.askMode || "worker"} mono />
                  <SummaryRow label="Environment" value={status.envFile} />
                </div>
                <div className="rounded-lg border">
                  <button
                    type="button"
                    aria-expanded={checklistOpen}
                    onClick={() => setChecklistOpen((v) => !v)}
                    className="hover:bg-muted/40 flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-xs font-medium transition-colors"
                  >
                    <span>Environment checklist ({readyCount}/{checklist.length})</span>
                    {checklistOpen ? <CaretDown className="size-3.5" aria-hidden /> : <CaretRight className="size-3.5" aria-hidden />}
                  </button>
                  {checklistOpen && (
                    <ul className="space-y-1.5 border-t p-2.5 text-xs">
                      {checklist.map((item) => (
                        <li key={item.label} className="flex items-center gap-2">
                          {item.ready ? (
                            <CheckCircle className="text-success size-3.5 shrink-0" weight="fill" aria-hidden />
                          ) : (
                            <WarningCircle className="text-muted-foreground size-3.5 shrink-0" aria-hidden />
                          )}
                          <span className="min-w-0 truncate">{item.label}</span>
                        </li>
                      ))}
                    </ul>
                  )}
                </div>
              </div>
            </Card>
          </div>
        </section>

        <section aria-label="AI providers" className="space-y-3">
          <div>
            <h3 className="text-sm font-semibold">AI Providers</h3>
            <p className="text-muted-foreground text-xs">Models and credentials used for Context Creator turns and build lanes.</p>
          </div>

          <div className={cn("grid gap-4", compact ? "lg:grid-cols-2" : "md:grid-cols-2")}>
            <Card className="flex flex-col justify-between gap-4 p-5">
              <div className="space-y-3">
                <div className="flex items-start justify-between gap-2">
                  <div className="flex items-center gap-2.5">
                    <Sparkle className="size-5 shrink-0" aria-hidden />
                    <div>
                      <h4 className="text-base font-semibold">agy (Cloud Worker)</h4>
                      <p className="text-muted-foreground text-xs">Google OAuth on GitHub Actions or Gemini API key</p>
                    </div>
                  </div>
                  <StatusBadge
                    connected={status.agy.connected}
                    pending={false}
                    label={status.agy.mode === "oauth" ? "OAuth · Worker" : status.agy.mode === "api_key" ? "API key" : undefined}
                  />
                </div>
                <p className="text-muted-foreground text-xs text-pretty">
                  {status.agy.mode === "oauth"
                    ? "Vercel sets T12_AGY_OAUTH=1 and dispatches Context Creator turns to GitHub Actions with AGY_OAUTH_TOKEN_B64."
                    : status.agy.mode === "api_key"
                      ? "GEMINI_API_KEY runs Context Creator turns directly from Vercel."
                      : "Set T12_AGY_OAUTH=1 + T12_CLOUD_ASK_MODE=worker in Vercel and upload OAuth secrets below."}
                </p>
                <div className="space-y-1 text-xs">
                  <span className="text-muted-foreground">Refresh OAuth token secret:</span>
                  <CommandCopyBar command={oauthRefreshCmd} className="bg-muted/40" />
                </div>
                {status.agy.error && <p className="text-muted-foreground text-xs text-pretty">{status.agy.error}</p>}
                <TestFeedback result={tests.agy} />
              </div>
              <div className="flex flex-wrap items-center gap-2 border-t pt-3">
                <Button type="button" size="sm" variant="outline" disabled={busy !== null} onClick={() => void runTest("agy")} aria-label="Test agy connection">
                  <ArrowClockwise className={cn(busy === "test:agy" && "animate-spin")} aria-hidden />
                  Test connection
                </Button>
              </div>
            </Card>

            <Card className="flex flex-col justify-between gap-4 p-5">
              <div className="space-y-3">
                <div className="flex items-start justify-between gap-2">
                  <div className="flex items-center gap-2.5">
                    <PlugsConnected className="size-5 shrink-0" aria-hidden />
                    <div>
                      <h4 className="text-base font-semibold">Claude / omp (Optional)</h4>
                      <p className="text-muted-foreground text-xs">Anthropic API harness for builds and fallback models</p>
                    </div>
                  </div>
                  <StatusBadge
                    connected={status.claude.connected}
                    pending={false}
                    label={status.claude.connected ? "API key" : "Optional"}
                  />
                </div>
                <p className="text-muted-foreground text-xs text-pretty">
                  {status.claude.connected
                    ? "ANTHROPIC_API_KEY is active in the cloud environment and ready for claude or omp roles."
                    : "Optional: add ANTHROPIC_API_KEY in Vercel and GitHub Actions secrets if you switch products to Claude models."}
                </p>
                <TestFeedback result={tests.claude} />
              </div>
              <div className="flex flex-wrap items-center gap-2 border-t pt-3">
                <Button type="button" size="sm" variant="outline" disabled={busy !== null} onClick={() => void runTest("claude")} aria-label="Test claude connection">
                  <ArrowClockwise className={cn(busy === "test:claude" && "animate-spin")} aria-hidden />
                  Test connection
                </Button>
              </div>
            </Card>
          </div>
        </section>
      </div>
    )
  }

  const submitAgyKey = async (e: FormEvent) => {
    e.preventDefault()
    const ok = await runAction("agy:apikey", "/api/setup/agy/apikey", { apiKey: agyKey, baseUrl: agyBaseURL })
    if (ok) {
      setAgyKey("")
      setAgyBaseURLDraft(null)
      setTests((prev) => ({ ...prev, agy: undefined }))
    }
  }

  const submitClaudeKey = async (e: FormEvent) => {
    e.preventDefault()
    const ok = await runAction("claude:apikey", "/api/setup/claude/apikey", { apiKey: claudeKey })
    if (ok) {
      setClaudeKey("")
      setTests((prev) => ({ ...prev, claude: undefined }))
    }
  }

  const ompLoginCmd = status.omp.profile === "default" ? "omp" : `omp --profile ${status.omp.profile}`

  return (
    <div className="space-y-4">
      {status.needsSetup && (
        <Alert>
          <PlugsConnected aria-hidden />
          <AlertTitle>Finish host connections to unlock the full factory</AlertTitle>
          <AlertDescription className="text-pretty">
            GitHub unlocks repository-backed products and issue imports. Connecting at least one AI harness (agy, omp, or Claude Code) is required to run conversations and builds. Existing terminal logins are detected automatically.
          </AlertDescription>
        </Alert>
      )}

      <div className={cn("grid gap-4", compact ? "lg:grid-cols-2" : "md:grid-cols-2")}>
        <Card className="flex flex-col justify-between gap-4 p-5">
          <div className="space-y-3">
            <div className="flex items-start justify-between gap-2">
              <div className="flex items-center gap-2">
                <GithubLogo className="size-5 shrink-0" aria-hidden />
                <div>
                  <h3 className="text-base font-semibold">GitHub</h3>
                  <p className="text-muted-foreground text-xs">Repositories, issues, and branches</p>
                </div>
              </div>
              <StatusBadge connected={status.github.connected} pending={status.github.flow?.state === "pending"} />
            </div>

            {status.github.connected ? (
              <div className="bg-muted/40 rounded-lg border px-3 py-2 text-xs">
                <p className="font-medium">
                  Signed in as <span className="font-mono">@{status.github.login}</span>
                </p>
                <p className="text-muted-foreground">
                  {status.github.repoCount ?? 0}
                  {status.github.repoCountTruncated ? "+" : ""} accessible repositories
                </p>
              </div>
            ) : (
              <p className="text-muted-foreground text-xs text-pretty">
                {status.github.error || "Sign in with GitHub so repository products and issue imports work without terminal setup."}
              </p>
            )}

            <FlowNotice flow={status.github.flow} onCancel={() => void runAction("gh:cancel", "/api/setup/github/cancel")} />
            <TestFeedback result={tests.github} />
          </div>

          <div className="flex flex-wrap items-center gap-2 border-t pt-3">
            <Button
              type="button"
              size="sm"
              disabled={!status.github.installed || busy !== null}
              onClick={() => void runAction("gh:start", "/api/setup/github/start")}
            >
              {status.github.flow?.state === "expired" || status.github.flow?.state === "failed"
                ? "Retry sign-in"
                : status.github.connected
                  ? "Reconnect GitHub"
                  : "Sign in with GitHub"}
            </Button>
            <Button type="button" size="sm" variant="outline" disabled={busy !== null} onClick={() => void runTest("github")} aria-label="Test github connection">
              <ArrowClockwise className={cn(busy === "test:github" && "animate-spin")} aria-hidden />
              Test connection
            </Button>
          </div>
        </Card>

        <AIProviderCard
          provider="agy"
          title="agy"
          subtitle="Google OAuth or Gemini API key"
          icon={<Sparkle className="size-5 shrink-0" aria-hidden />}
          connected={status.agy.connected}
          statusLabel={status.agy.mode === "api_key" ? "API key" : status.agy.mode === "oauth" ? "OAuth" : undefined}
          installed={status.agy.installed}
          mode={status.agy.mode}
          oauthPresent={status.agy.oauthPresent}
          apiKeySet={status.agy.apiKeySet}
          apiKeyMask={status.agy.apiKeyMask}
          error={status.agy.error}
          flow={status.agy.flow}
          tab={agyTab}
          onTabChange={setAgyTabDraft}
          oauthLabel="Google OAuth"
          apiKeyLabel="Gemini API key"
          oauthDescription={
            status.agy.oauthPresent
              ? "Google OAuth token files for agy are present on this host."
              : "Sign in with Google for agy. On SSH hosts, SSH markers are automatically cleared."
          }
          switchOAuthLabel="Switch to Google OAuth"
          startOAuthLabel="Sign in with Google"
          reconnectOAuthLabel="Reconnect agy"
          keyInputId="setup-agy-key"
          keyInputLabel="Gemini API key"
          keyPlaceholder="AIza..."
          keyValue={agyKey}
          onKeyChange={setAgyKey}
          extraFields={
            <div className="grid gap-1">
              <Label htmlFor="setup-agy-base-url">Custom Gemini base URL (optional)</Label>
              <Input
                id="setup-agy-base-url"
                type="url"
                autoComplete="off"
                value={agyBaseURL}
                onChange={(e) => setAgyBaseURLDraft(e.target.value)}
                placeholder="https://generativelanguage.googleapis.com"
              />
            </div>
          }
          onStartOAuth={() => void runAction("agy:start", "/api/setup/agy/oauth/start")}
          onCancelOAuth={() => void runAction("agy:cancel", "/api/setup/agy/oauth/cancel")}
          onSwitchOAuth={() => void runAction("agy:mode", "/api/setup/agy/mode", { mode: "oauth" })}
          onSaveKey={(e) => void submitAgyKey(e)}
          onTest={() => void runTest("agy")}
          testing={busy === "test:agy"}
          disabled={busy !== null}
          testResult={tests.agy}
        />

        <Card className="flex flex-col justify-between gap-4 p-5">
          <div className="space-y-3">
            <div className="flex items-start justify-between gap-2">
              <div className="flex items-center gap-2">
                <TerminalWindow className="size-5 shrink-0" aria-hidden />
                <div>
                  <h3 className="text-base font-semibold">omp</h3>
                  <p className="text-muted-foreground text-xs">Host or worker omp profile login</p>
                </div>
              </div>
              <StatusBadge
                connected={status.omp.connected}
                pending={status.omp.flow?.state === "pending"}
                label={status.omp.connected ? status.omp.profile : undefined}
              />
            </div>

            <div className="grid gap-1.5">
              <span className="text-muted-foreground text-xs font-medium">omp profile</span>
              <div role="group" aria-label="omp profile" className="bg-muted/60 grid grid-cols-2 rounded-lg border p-0.5">
                {(
                  [
                    { id: "t12-worker", label: "t12-worker" },
                    { id: "default", label: "default" },
                  ] as const
                ).map((item) => {
                  const active = status.omp.profile === item.id
                  return (
                    <button
                      key={item.id}
                      type="button"
                      aria-pressed={active}
                      disabled={busy !== null}
                      onClick={() => void runAction(`omp:profile:${item.id}`, "/api/setup/omp/profile", { profile: item.id })}
                      className={cn(
                        "rounded-md px-2.5 py-1.5 font-mono text-xs font-medium transition-colors",
                        active ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground",
                      )}
                    >
                      {item.label}
                    </button>
                  )
                })}
              </div>
              {status.omp.profile !== "t12-worker" && status.omp.profile !== "default" && (
                <p className="text-muted-foreground text-xs">
                  Active custom profile: <span className="font-mono">{status.omp.profile}</span>
                </p>
              )}
            </div>

            {status.omp.connected ? (
              <p className="text-muted-foreground text-xs text-pretty">
                Credentials for omp profile <span className="font-mono">{status.omp.profile}</span> are present on this host.
              </p>
            ) : (
              <div className="space-y-2 text-xs">
                <p className="text-muted-foreground text-pretty">
                  Run <code className="font-mono">{ompLoginCmd}</code> and type <code className="font-mono">/login</code>, then click Connect omp or Test connection.
                </p>
                <CommandCopyBar command={ompLoginCmd} className="bg-muted/40" />
              </div>
            )}

            <FlowNotice flow={status.omp.flow} onCancel={() => void runAction("omp:cancel", "/api/setup/omp/login/cancel")} />
            {status.omp.error && <p className="text-muted-foreground text-xs text-pretty">{status.omp.error}</p>}
            <TestFeedback result={tests.omp} />
          </div>

          <div className="flex flex-wrap items-center gap-2 border-t pt-3">
            <Button
              type="button"
              size="sm"
              disabled={!status.omp.installed || busy !== null}
              onClick={() => void runAction("omp:start", "/api/setup/omp/login/start")}
            >
              {status.omp.flow?.state === "expired" || status.omp.flow?.state === "failed"
                ? "Retry sign-in"
                : status.omp.authPresent
                  ? "Reconnect omp"
                  : "Connect omp"}
            </Button>
            <Button type="button" size="sm" variant="outline" disabled={busy !== null} onClick={() => void runTest("omp")} aria-label="Test omp connection">
              <ArrowClockwise className={cn(busy === "test:omp" && "animate-spin")} aria-hidden />
              Test connection
            </Button>
          </div>
        </Card>

        <AIProviderCard
          provider="claude"
          title="Claude Code"
          subtitle="Claude OAuth or Anthropic API key"
          icon={<PlugsConnected className="size-5 shrink-0" aria-hidden />}
          connected={status.claude.connected}
          statusLabel={
            status.claude.mode === "api_key"
              ? "API key"
              : status.claude.mode === "oauth"
                ? "OAuth"
                : status.claude.mode === "omp"
                  ? "omp"
                  : undefined
          }
          installed={status.claude.claudeInstalled}
          mode={status.claude.mode}
          oauthPresent={status.claude.oauthPresent}
          apiKeySet={status.claude.apiKeySet}
          apiKeyMask={status.claude.apiKeyMask}
          error={status.claude.error}
          flow={status.claude.flow}
          tab={claudeTab}
          onTabChange={setClaudeTabDraft}
          oauthLabel="Claude OAuth"
          apiKeyLabel="Anthropic API key"
          oauthDescription={
            status.claude.oauthPresent
              ? status.claude.account
                ? `Signed in via Claude OAuth (${status.claude.account}).`
                : "Claude Code OAuth session is active."
              : status.claude.ompPresent
                ? "Existing omp Claude session detected on this host."
                : "Connect Claude Code via Anthropic OAuth for this factory without editing shell config files."
          }
          oauthMeta={
            status.claude.configDir && (
              <p className="text-muted-foreground truncate font-mono text-[0.6875rem]">CLAUDE_CONFIG_DIR={status.claude.configDir}</p>
            )
          }
          switchOAuthLabel="Switch to Claude OAuth"
          startOAuthLabel="Sign in with Claude"
          reconnectOAuthLabel="Reconnect Claude"
          keyInputId="setup-claude-key"
          keyInputLabel="Anthropic API key"
          keyPlaceholder="sk-ant-..."
          keyValue={claudeKey}
          onKeyChange={setClaudeKey}
          onStartOAuth={() => void runAction("claude:start", "/api/setup/claude/oauth/start")}
          onCancelOAuth={() => void runAction("claude:cancel", "/api/setup/claude/oauth/cancel")}
          onSwitchOAuth={() => void runAction("claude:mode", "/api/setup/claude/mode", { mode: "oauth" })}
          onSaveKey={(e) => void submitClaudeKey(e)}
          onTest={() => void runTest("claude")}
          testing={busy === "test:claude"}
          disabled={busy !== null}
          testResult={tests.claude}
        />
      </div>

      {status.envFile && (
        <p className="text-muted-foreground text-xs">
          Host credentials save privately at <code className="font-mono">{status.envFile}</code> (mode 0600) outside worker cages and apply to new conversations immediately.
        </p>
      )}
    </div>
  )
}

export function ConnectionsPageView() {
  const session = useApp((s) => s.session)
  if (!session?.signedIn || !session.operator) {
    return (
      <PageBody>
        <Empty className="border">
          <EmptyHeader>
            <EmptyMedia variant="icon">
              <ShieldSlash aria-hidden />
            </EmptyMedia>
            <EmptyTitle>Operator access required</EmptyTitle>
            <EmptyDescription>Only an Operator can manage host credentials for GitHub, agy, omp, and Claude Code.</EmptyDescription>
          </EmptyHeader>
          <Button render={<Link to="/" />} nativeButton={false} variant="outline">
            Back to conversations
          </Button>
        </Empty>
      </PageBody>
    )
  }

  return (
    <PageBody>
      <PageHeader
        title="Connections"
        description="Sign in to GitHub and configure agy, omp, or Claude Code authentication without leaving the app."
        actions={
          <Link to="/" className="text-muted-foreground hover:text-foreground text-sm underline-offset-4 hover:underline">
            Back to conversations
          </Link>
        }
      />
      <ConnectionsPanel />
    </PageBody>
  )
}
