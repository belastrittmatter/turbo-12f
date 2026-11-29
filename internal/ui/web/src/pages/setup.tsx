import {
  ArrowClockwise,
  Buildings,
  ArrowSquareOut,
  CheckCircle,
  CloudCheck,
  DotsThree,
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
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { readCache, writeCache } from "@/lib/cache"
import { useApp } from "@/lib/store"
import { cn } from "@/lib/utils"

type AuthTab = "oauth" | "api_key"
type ProviderName = "github" | "agy" | "omp" | "claude"
type CardKey = ProviderName | "worker"
type CardTone = "connected" | "attention" | "idle" | "checking"

type DetailRow = { label: string; value: ReactNode; mono?: boolean; title?: string }

type PrimaryAction = {
  label: string
  ariaLabel?: string
  onClick?: () => void
  href?: string
  disabled?: boolean
  isTest?: boolean
  testing?: boolean
}

type ConnectionCardModel = {
  key: CardKey
  name: string
  icon: ReactNode
  tone: CardTone
  statusLabel: string
  summary: string
  details: DetailRow[]
  primary: PrimaryAction
  manageTitle: string
  manageDescription: string
  manage: ReactNode
  actions: ReactNode
}

function isFlowFailed(flow?: SetupFlow): boolean {
  return flow?.state === "expired" || flow?.state === "failed"
}

function resolveStatus({
  connected,
  flow,
  test,
  checking,
  degraded = false,
}: {
  connected: boolean
  flow?: SetupFlow
  test?: SetupTestResult
  checking: boolean
  degraded?: boolean
}): { tone: CardTone; label: string } {
  if (flow?.state === "pending") return { tone: "checking", label: "Waiting for sign-in" }
  if (checking) return { tone: "checking", label: "Checking" }
  if (isFlowFailed(flow) || test?.ok === false || degraded) return { tone: "attention", label: "Needs attention" }
  if (connected) return { tone: "connected", label: "Connected" }
  return { tone: "idle", label: "Not connected" }
}

function flowOrTestSummary(flow?: SetupFlow, test?: SetupTestResult): string | undefined {
  if (flow?.state === "pending") return flow.message || "Finish sign-in to connect."
  if (isFlowFailed(flow)) return flow?.error || "Sign-in did not finish. Try again."
  if (test?.ok === false) return test.error || "Connection check failed."
  if (test?.ok) return test.message || "Connection verified."
  return undefined
}

function codeRows(flow?: SetupFlow, copyLabel = "Copy sign-in code"): DetailRow[] {
  if (flow?.state !== "pending") return []
  if (flow.userCode) {
    return [
      {
        label: "Code",
        value: (
          <span className="inline-flex items-center gap-1">
            <span className="font-mono font-semibold tracking-wider">{flow.userCode}</span>
            <CopyButton text={flow.userCode} label={copyLabel} />
          </span>
        ),
      },
    ]
  }
  if (flow.command) return [{ label: "Command", value: flow.command, mono: true, title: flow.command }]
  return []
}

function pickPrimary({
  provider,
  flow,
  connected,
  testFailed,
  connectLabel,
  reconnectLabel,
  onConnect,
  connectDisabled,
  onTest,
  testing,
  onManage,
  busy,
}: {
  provider: string
  flow?: SetupFlow
  connected: boolean
  testFailed: boolean
  connectLabel: string
  reconnectLabel: string
  onConnect: () => void
  connectDisabled: boolean
  onTest: () => void
  testing: boolean
  onManage: () => void
  busy: boolean
}): PrimaryAction {
  if (flow?.state === "pending") {
    return flow.verificationUrl
      ? { label: "Open verification page", href: flow.verificationUrl }
      : { label: "Finish sign-in", onClick: onManage }
  }
  if (isFlowFailed(flow)) return { label: "Retry sign-in", onClick: onConnect, disabled: connectDisabled || busy }
  if (!connected) return { label: connectLabel, onClick: onConnect, disabled: connectDisabled || busy }
  if (testFailed) return { label: reconnectLabel, onClick: onConnect, disabled: connectDisabled || busy }
  return { label: "Test connection", ariaLabel: `Test ${provider} connection`, onClick: onTest, disabled: busy, isTest: true, testing }
}

function StatusBadge({ tone, label }: { tone: CardTone; label: string }) {
  if (tone === "connected") {
    return (
      <Badge variant="default" className="gap-1">
        <CheckCircle className="size-3" weight="fill" aria-hidden />
        {label}
      </Badge>
    )
  }
  if (tone === "attention") {
    return (
      <Badge variant="destructive" className="gap-1">
        <WarningCircle className="size-3" aria-hidden />
        {label}
      </Badge>
    )
  }
  if (tone === "checking") {
    return (
      <Badge variant="secondary" className="gap-1">
        <ArrowClockwise className="size-3 animate-spin" aria-hidden />
        {label}
      </Badge>
    )
  }
  return <Badge variant="outline">{label}</Badge>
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

function AuthManageBody({
  title,
  mode,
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
  keyInputId,
  keyInputLabel,
  keyPlaceholder,
  keyValue,
  onKeyChange,
  extraFields,
  onCancelOAuth,
  onSwitchOAuth,
  onSaveKey,
  disabled,
  testResult,
}: {
  title: string
  mode: string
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
  keyInputId: string
  keyInputLabel: string
  keyPlaceholder: string
  keyValue: string
  onKeyChange: (next: string) => void
  extraFields?: ReactNode
  onCancelOAuth: () => void
  onSwitchOAuth: () => void
  onSaveKey: (e: FormEvent) => void
  disabled: boolean
  testResult?: SetupTestResult
}) {
  return (
    <>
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
    </>
  )
}

function ReadinessHeader({
  icon,
  title,
  description,
  ready,
  total,
  countLabel,
  allReady,
  action,
}: {
  icon: ReactNode
  title: string
  description: ReactNode
  ready: number
  total: number
  countLabel: string
  allReady: boolean
  action?: ReactNode
}) {
  return (
    <Card className={cn("gap-3 p-4 sm:p-5", allReady ? "border-emerald-500/30 bg-emerald-500/[0.03]" : "border-amber-500/40 bg-amber-500/[0.04]")}>
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="flex min-w-0 items-start gap-3">
          <div
            className={cn(
              "grid size-10 shrink-0 place-items-center rounded-xl border",
              allReady
                ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400"
                : "border-amber-500/30 bg-amber-500/10 text-amber-600 dark:text-amber-400",
            )}
          >
            {icon}
          </div>
          <div className="min-w-0 space-y-1">
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-sm font-semibold">{title}</h2>
              <Badge variant={allReady ? "default" : "secondary"}>{countLabel}</Badge>
            </div>
            <p className="text-muted-foreground max-w-3xl text-xs text-pretty">{description}</p>
          </div>
        </div>
        {action}
      </div>
      <div className="flex gap-1" role="presentation">
        {Array.from({ length: total }, (_, i) => (
          <span key={i} className={cn("h-1 flex-1 rounded-full", i < ready ? "bg-emerald-500" : "bg-muted")} />
        ))}
      </div>
    </Card>
  )
}

function ConnectionCard({ model, onManage }: { model: ConnectionCardModel; onManage: () => void }) {
  const { primary } = model
  return (
    <Card role="group" aria-label={model.name} className="h-full gap-0 py-0">
      <div className="flex items-center gap-3 px-4 pt-4">
        <div className="bg-muted text-foreground grid size-10 shrink-0 place-items-center rounded-xl border">{model.icon}</div>
        <div className="min-w-0 space-y-1">
          <h3 className="truncate text-sm font-semibold">{model.name}</h3>
          <StatusBadge tone={model.tone} label={model.statusLabel} />
        </div>
      </div>

      <p className="text-muted-foreground mt-3 truncate px-4 text-xs" title={model.summary}>
        {model.summary}
      </p>

      <dl className="bg-muted/30 mx-4 mt-3 mb-4 min-h-[7rem] rounded-lg border px-3 py-1 text-xs">
        {model.details.map((row) => (
          <div key={row.label} className="flex items-center justify-between gap-3 border-b py-1.5 last:border-0">
            <dt className="text-muted-foreground shrink-0">{row.label}</dt>
            <dd
              className={cn("min-w-0 truncate text-right font-medium", row.mono && "font-mono text-[0.6875rem]")}
              title={row.title ?? (typeof row.value === "string" ? row.value : undefined)}
            >
              {row.value}
            </dd>
          </div>
        ))}
      </dl>

      <div className="mt-auto flex items-center gap-2 border-t px-4 py-3">
        {primary.href ? (
          <Button className="min-w-0 flex-1" render={<a href={primary.href} target="_blank" rel="noopener noreferrer" />}>
            {primary.label}
            <ArrowSquareOut aria-hidden />
          </Button>
        ) : (
          <Button type="button" className="min-w-0 flex-1" disabled={primary.disabled} aria-label={primary.ariaLabel} onClick={primary.onClick}>
            {primary.isTest && <ArrowClockwise className={cn(primary.testing && "animate-spin")} aria-hidden />}
            <span className="truncate">{primary.label}</span>
          </Button>
        )}
        <Button type="button" variant="outline" size="icon" aria-label={`More options for ${model.name}`} title="More options" onClick={onManage}>
          <DotsThree weight="bold" aria-hidden />
        </Button>
      </div>
    </Card>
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
  const [manage, setManage] = useState<CardKey | null>(null)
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

  const anyBusy = busy !== null
  const isChecking = (p: ProviderName) => busy === `test:${p}` || (busy === "test:all" && p !== "omp")
  const openManage = (key: CardKey) => () => setManage(key)

  const testAction = (p: ProviderName, name: string) => (
    <Button type="button" variant="outline" disabled={anyBusy} onClick={() => void runTest(p)} aria-label={`Run ${name} connection test`}>
      <ArrowClockwise className={cn(busy === `test:${p}` && "animate-spin")} aria-hidden />
      Test connection
    </Button>
  )

  const agyTab: AuthTab = agyTabDraft ?? (status.agy.mode === "api_key" ? "api_key" : "oauth")
  const claudeTab: AuthTab = claudeTabDraft ?? (status.claude.mode === "api_key" ? "api_key" : "oauth")
  const agyBaseURL = agyBaseURLDraft ?? status.agy.baseUrl ?? ""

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

  let models: ConnectionCardModel[]
  let header: ReactNode
  let footnote: ReactNode = null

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
    const readOnlyNote = (
      <p className="text-muted-foreground text-xs text-pretty">
        Managed in your cloud environment. This page shows status only and cannot change these settings.
      </p>
    )

    const githubStatus = resolveStatus({ connected: status.github.connected, test: tests.github, checking: isChecking("github") })
    const agyStatus = resolveStatus({ connected: status.agy.connected, test: tests.agy, checking: isChecking("agy") })
    const claudeStatus = resolveStatus({ connected: status.claude.connected, test: tests.claude, checking: isChecking("claude") })
    const workerStatus = resolveStatus({ connected: cloud.workerReady, checking: false, degraded: !cloud.workerReady })

    const cloudTest = (p: ProviderName): PrimaryAction => ({
      label: "Test connection",
      ariaLabel: `Test ${p} connection`,
      onClick: () => void runTest(p),
      disabled: anyBusy,
      isTest: true,
      testing: busy === `test:${p}`,
    })

    models = [
      {
        key: "github",
        name: "GitHub & state",
        icon: <GithubLogo className="size-5" aria-hidden />,
        statusLabel: githubStatus.label,
        tone: githubStatus.tone,
        summary:
          flowOrTestSummary(undefined, tests.github) ??
          (status.github.connected
            ? "Repositories and project state are reachable."
            : status.github.error || "Set GITHUB_TOKEN with repo and workflow scopes."),
        details: [
          { label: "Account", value: status.github.login ? `@${status.github.login}` : "—", mono: true },
          { label: "Default owner", value: owner, mono: true },
          {
            label: "Repositories",
            value: status.github.connected ? `${status.github.repoCount ?? 0}${status.github.repoCountTruncated ? "+" : ""}` : "—",
          },
          { label: "State repo", value: `${cloud.stateRepo || "unset"} (${cloud.stateBranch || "main"})`, mono: true },
        ],
        primary: cloudTest("github"),
        manageTitle: "GitHub & state",
        manageDescription: "Repository access and the state repository used by the cloud factory.",
        manage: (
          <>
            {readOnlyNote}
            {!status.github.connected && (
              <p className="text-muted-foreground text-xs text-pretty">
                {status.github.error || "Set GITHUB_TOKEN in Vercel environment variables with repo and workflow scopes."}
              </p>
            )}
            <TestFeedback result={tests.github} />
          </>
        ),
        actions: testAction("github", "GitHub"),
      },
      {
        key: "worker",
        name: "Cloud worker",
        icon: <CloudCheck className="size-5" aria-hidden />,
        statusLabel: workerStatus.label,
        tone: workerStatus.tone,
        summary: cloud.workerReady ? "GitHub Actions worker is ready for builds." : "Worker setup is incomplete.",
        details: [
          { label: "Workflow", value: `${cloud.workflowRepo || "unset"}/${cloud.workflowFile || "t12-worker.yml"}`, mono: true },
          { label: "Ask routing", value: cloud.askMode || "worker", mono: true },
          { label: "Environment", value: status.envFile },
          { label: "Checks", value: `${readyCount} of ${checklist.length} ready` },
        ],
        primary: { label: "View checklist", onClick: openManage("worker") },
        manageTitle: "Cloud worker",
        manageDescription: "GitHub Actions execution and environment health.",
        manage: (
          <>
            {readOnlyNote}
            <div className="rounded-lg border">
              <p className="border-b px-3 py-2 text-xs font-medium">
                Environment checklist ({readyCount}/{checklist.length})
              </p>
              <ul className="space-y-1.5 p-2.5 text-xs">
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
            </div>
          </>
        ),
        actions: null,
      },
      {
        key: "agy",
        name: "agy",
        icon: <Sparkle className="size-5" aria-hidden />,
        statusLabel: agyStatus.label,
        tone: agyStatus.tone,
        summary:
          flowOrTestSummary(undefined, tests.agy) ??
          (status.agy.connected
            ? status.agy.mode === "oauth"
              ? "Runs on the cloud worker with Google sign-in."
              : "Runs from the cloud app with your Gemini key."
            : status.agy.error || "Add Google sign-in or a Gemini key in the cloud environment."),
        details: [
          { label: "Mode", value: status.agy.mode === "oauth" ? "Google OAuth" : status.agy.mode === "api_key" ? "API key" : "Not set" },
          { label: "Runs on", value: status.agy.mode === "api_key" ? "Cloud app" : "GitHub Actions" },
          { label: "Routing", value: cloud.askMode || "worker", mono: true },
          { label: "Secret", value: status.agy.mode === "oauth" ? "AGY_OAUTH_TOKEN_B64" : status.agy.mode === "api_key" ? "GEMINI_API_KEY" : "—", mono: true },
        ],
        primary: cloudTest("agy"),
        manageTitle: "agy",
        manageDescription: "Google OAuth on GitHub Actions or a Gemini API key.",
        manage: (
          <>
            {readOnlyNote}
            <p className="text-muted-foreground text-xs text-pretty">
              {status.agy.mode === "oauth"
                ? "Vercel sets T12_AGY_OAUTH=1 and dispatches Context Creator turns to GitHub Actions with AGY_OAUTH_TOKEN_B64."
                : status.agy.mode === "api_key"
                  ? "GEMINI_API_KEY runs Context Creator turns directly from Vercel."
                  : "Set T12_AGY_OAUTH=1 + T12_CLOUD_ASK_MODE=worker in Vercel and upload OAuth secrets."}
            </p>
            <div className="space-y-1 text-xs">
              <span className="text-muted-foreground">Refresh OAuth token secret:</span>
              <CommandCopyBar command={oauthRefreshCmd} className="bg-muted/40" />
            </div>
            {status.agy.error && <p className="text-muted-foreground text-xs text-pretty">{status.agy.error}</p>}
            <TestFeedback result={tests.agy} />
          </>
        ),
        actions: testAction("agy", "agy"),
      },
      {
        key: "claude",
        name: "Claude",
        icon: <PlugsConnected className="size-5" aria-hidden />,
        statusLabel: claudeStatus.label,
        tone: claudeStatus.tone,
        summary:
          flowOrTestSummary(undefined, tests.claude) ??
          (status.claude.connected ? "Anthropic key is active for builds." : "Optional. Add an Anthropic key to use Claude models."),
        details: [
          { label: "Mode", value: status.claude.connected ? "API key" : "Not set" },
          { label: "Secret", value: status.claude.connected ? "ANTHROPIC_API_KEY" : "—", mono: true },
          { label: "Role", value: "Optional" },
        ],
        primary: cloudTest("claude"),
        manageTitle: "Claude",
        manageDescription: "Anthropic API key for builds and fallback models.",
        manage: (
          <>
            {readOnlyNote}
            <p className="text-muted-foreground text-xs text-pretty">
              {status.claude.connected
                ? "ANTHROPIC_API_KEY is active in the cloud environment and ready for claude or omp roles."
                : "Optional: add ANTHROPIC_API_KEY in Vercel and GitHub Actions secrets if you switch projects to Claude models."}
            </p>
            <TestFeedback result={tests.claude} />
          </>
        ),
        actions: testAction("claude", "Claude"),
      },
    ]

    header = (
      <ReadinessHeader
        icon={<CloudCheck className="size-5" aria-hidden />}
        title={status.needsSetup ? "Finish cloud setup to unlock the factory" : "Cloud factory ready"}
        description={
          <>
            Serverless app with GitHub as the source of truth (<span className="font-mono">{cloud.stateRepo || "state repo"}</span>) and GitHub Actions workers.
            Settings are managed in the cloud and shown here read-only.
          </>
        }
        ready={readyCount}
        total={checklist.length}
        countLabel={`${readyCount}/${checklist.length} checks ready`}
        allReady={allReady}
        action={
          <Button type="button" size="sm" variant="outline" disabled={anyBusy} onClick={() => void runAllTests()}>
            <ArrowClockwise className={cn(busy === "test:all" && "animate-spin")} aria-hidden />
            Test all connections
          </Button>
        }
      />
    )
  } else {
    const ompLoginCmd = status.omp.profile === "default" ? "omp" : `omp --profile ${status.omp.profile}`
    const gh = status.github
    const agy = status.agy
    const omp = status.omp
    const claude = status.claude

    const ghStatus = resolveStatus({ connected: gh.connected, flow: gh.flow, test: tests.github, checking: isChecking("github") })
    const agyStatus = resolveStatus({ connected: agy.connected, flow: agy.flow, test: tests.agy, checking: isChecking("agy") })
    const ompStatus = resolveStatus({ connected: omp.connected, flow: omp.flow, test: tests.omp, checking: isChecking("omp") })
    const claudeStatus = resolveStatus({ connected: claude.connected, flow: claude.flow, test: tests.claude, checking: isChecking("claude") })

    const startGitHub = () => void runAction("gh:start", "/api/setup/github/start")
    const startAgy = () => void runAction("agy:start", "/api/setup/agy/oauth/start")
    const startOmp = () => void runAction("omp:start", "/api/setup/omp/login/start")
    const startClaude = () => void runAction("claude:start", "/api/setup/claude/oauth/start")

    const agyReconnectLabel = agy.oauthPresent ? "Reconnect agy" : "Sign in with Google"
    const claudeReconnectLabel = claude.oauthPresent ? "Reconnect Claude" : "Sign in with Claude"
    const ompStartLabel = omp.authPresent ? "Reconnect omp" : "Connect omp"

    const agyKeyMode = agy.mode === "api_key"
    const claudeKeyMode = claude.mode === "api_key"

    const claudeModeLabel =
      claude.mode === "api_key" ? "API key" : claude.mode === "oauth" ? "Claude OAuth" : claude.mode === "omp" ? "omp session" : "Not set"

    const inline = (label: string, onClick: () => void, disabled: boolean) => (
      <Button type="button" disabled={disabled} onClick={onClick}>
        {label}
      </Button>
    )

    models = [
      {
        key: "github",
        name: "GitHub",
        icon: <GithubLogo className="size-5" aria-hidden />,
        statusLabel: ghStatus.label,
        tone: ghStatus.tone,
        summary:
          flowOrTestSummary(gh.flow, tests.github) ??
          (gh.connected
            ? "Repositories, issues and branches are ready for projects."
            : gh.error || (gh.installed ? "Sign in so projects can use your repositories." : "GitHub CLI is not installed on this host.")),
        details: [
          ...codeRows(gh.flow, "Copy GitHub device code"),
          { label: "Account", value: gh.connected && gh.login ? `@${gh.login}` : "Not signed in", mono: gh.connected },
          { label: "Repositories", value: gh.connected ? `${gh.repoCount ?? 0}${gh.repoCountTruncated ? "+" : ""}` : "—" },
          { label: "GitHub CLI", value: gh.installed ? "Installed" : "Not found" },
        ],
        primary: pickPrimary({
          provider: "github",
          flow: gh.flow,
          connected: gh.connected,
          testFailed: tests.github?.ok === false,
          connectLabel: "Sign in with GitHub",
          reconnectLabel: "Reconnect GitHub",
          onConnect: startGitHub,
          connectDisabled: !gh.installed,
          onTest: () => void runTest("github"),
          testing: busy === "test:github",
          onManage: openManage("github"),
          busy: anyBusy,
        }),
        manageTitle: "GitHub",
        manageDescription: "Sign in so projects can use your repositories, issues and branches.",
        manage: (
          <>
            {gh.connected ? (
              <div className="bg-muted/40 rounded-lg border px-3 py-2 text-xs">
                <p className="font-medium">
                  Signed in as <span className="font-mono">@{gh.login}</span>
                </p>
                <p className="text-muted-foreground">
                  {gh.repoCount ?? 0}
                  {gh.repoCountTruncated ? "+" : ""} accessible repositories
                </p>
              </div>
            ) : (
              <p className="text-muted-foreground text-xs text-pretty">
                {gh.error || "Sign in with GitHub so repository projects and issue imports work without terminal setup."}
              </p>
            )}
            <FlowNotice flow={gh.flow} onCancel={() => void runAction("gh:cancel", "/api/setup/github/cancel")} />
            <TestFeedback result={tests.github} />
          </>
        ),
        actions: (
          <>
            {testAction("github", "GitHub")}
            {inline(
              isFlowFailed(gh.flow) ? "Retry sign-in" : gh.connected ? "Reconnect GitHub" : "Sign in with GitHub",
              startGitHub,
              !gh.installed || anyBusy,
            )}
          </>
        ),
      },
      {
        key: "agy",
        name: "agy",
        icon: <Sparkle className="size-5" aria-hidden />,
        statusLabel: agyStatus.label,
        tone: agyStatus.tone,
        summary:
          flowOrTestSummary(agy.flow, tests.agy) ??
          (agy.connected
            ? agyKeyMode
              ? "Using your Gemini API key."
              : "Signed in with Google."
            : agy.error || (agy.installed ? "Sign in with Google or add a Gemini API key." : "agy is not installed on this host.")),
        details: [
          ...codeRows(agy.flow),
          { label: "Mode", value: agyKeyMode ? "API key" : agy.mode === "oauth" ? "Google OAuth" : "Not set" },
          { label: "Credentials", value: agy.apiKeySet ? agy.apiKeyMask || "Saved" : agy.oauthPresent ? "Token files found" : "None", mono: agy.apiKeySet },
          { label: "Endpoint", value: agy.baseUrl || "Default", mono: Boolean(agy.baseUrl) },
          { label: "agy CLI", value: agy.installed ? "Installed" : "Not found" },
        ].slice(0, 4),
        primary: pickPrimary({
          provider: "agy",
          flow: agy.flow,
          connected: agy.connected,
          testFailed: tests.agy?.ok === false,
          connectLabel: agyKeyMode ? "Update API key" : "Sign in with Google",
          reconnectLabel: agyKeyMode ? "Update API key" : agyReconnectLabel,
          onConnect: agyKeyMode
            ? () => {
                setAgyTabDraft("api_key")
                setManage("agy")
              }
            : startAgy,
          connectDisabled: !agyKeyMode && !agy.installed,
          onTest: () => void runTest("agy"),
          testing: busy === "test:agy",
          onManage: openManage("agy"),
          busy: anyBusy,
        }),
        manageTitle: "agy",
        manageDescription: "Choose how agy signs in: Google OAuth or a Gemini API key.",
        manage: (
          <AuthManageBody
            title="agy"
            mode={agy.mode}
            apiKeySet={agy.apiKeySet}
            apiKeyMask={agy.apiKeyMask}
            error={agy.error}
            flow={agy.flow}
            tab={agyTab}
            onTabChange={setAgyTabDraft}
            oauthLabel="Google OAuth"
            apiKeyLabel="Gemini API key"
            oauthDescription={
              agy.oauthPresent
                ? "Google OAuth token files for agy are present on this host."
                : "Sign in with Google for agy. On SSH hosts, SSH markers are automatically cleared."
            }
            switchOAuthLabel="Switch to Google OAuth"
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
            onCancelOAuth={() => void runAction("agy:cancel", "/api/setup/agy/oauth/cancel")}
            onSwitchOAuth={() => void runAction("agy:mode", "/api/setup/agy/mode", { mode: "oauth" })}
            onSaveKey={(e) => void submitAgyKey(e)}
            disabled={anyBusy}
            testResult={tests.agy}
          />
        ),
        actions: (
          <>
            {testAction("agy", "agy")}
            {agyTab === "oauth" && inline(isFlowFailed(agy.flow) ? "Retry sign-in" : agyReconnectLabel, startAgy, !agy.installed || anyBusy)}
          </>
        ),
      },
      {
        key: "omp",
        name: "omp",
        icon: <TerminalWindow className="size-5" aria-hidden />,
        statusLabel: ompStatus.label,
        tone: ompStatus.tone,
        summary:
          flowOrTestSummary(omp.flow, tests.omp) ??
          (omp.connected
            ? `Profile ${omp.profile} is signed in.`
            : omp.error || (omp.installed ? "Sign in to omp to use it for builds." : "omp is not installed on this host.")),
        details: [
          ...codeRows(omp.flow),
          { label: "Profile", value: omp.profile, mono: true },
          { label: "Credentials", value: omp.authPresent || omp.connected ? "Found" : "Missing" },
          { label: "omp CLI", value: omp.installed ? "Installed" : "Not found" },
        ],
        primary: pickPrimary({
          provider: "omp",
          flow: omp.flow,
          connected: omp.connected,
          testFailed: tests.omp?.ok === false,
          connectLabel: ompStartLabel,
          reconnectLabel: "Reconnect omp",
          onConnect: startOmp,
          connectDisabled: !omp.installed,
          onTest: () => void runTest("omp"),
          testing: busy === "test:omp",
          onManage: openManage("omp"),
          busy: anyBusy,
        }),
        manageTitle: "omp",
        manageDescription: "Pick the omp profile and sign in on this host.",
        manage: (
          <>
            <div className="grid gap-1.5">
              <span className="text-muted-foreground text-xs font-medium">omp profile</span>
              <div role="group" aria-label="omp profile" className="bg-muted/60 grid grid-cols-2 rounded-lg border p-0.5">
                {(
                  [
                    { id: "t12-worker", label: "t12-worker" },
                    { id: "default", label: "default" },
                  ] as const
                ).map((item) => {
                  const active = omp.profile === item.id
                  return (
                    <button
                      key={item.id}
                      type="button"
                      aria-pressed={active}
                      disabled={anyBusy}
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
              {omp.profile !== "t12-worker" && omp.profile !== "default" && (
                <p className="text-muted-foreground text-xs">
                  Active custom profile: <span className="font-mono">{omp.profile}</span>
                </p>
              )}
            </div>

            {omp.connected ? (
              <p className="text-muted-foreground text-xs text-pretty">
                Credentials for omp profile <span className="font-mono">{omp.profile}</span> are present on this host.
              </p>
            ) : (
              <div className="space-y-2 text-xs">
                <p className="text-muted-foreground text-pretty">
                  Run <code className="font-mono">{ompLoginCmd}</code> and type <code className="font-mono">/login</code>, then click Connect omp or Test connection.
                </p>
                <CommandCopyBar command={ompLoginCmd} className="bg-muted/40" />
              </div>
            )}

            <FlowNotice flow={omp.flow} onCancel={() => void runAction("omp:cancel", "/api/setup/omp/login/cancel")} />
            {omp.error && <p className="text-muted-foreground text-xs text-pretty">{omp.error}</p>}
            <TestFeedback result={tests.omp} />
          </>
        ),
        actions: (
          <>
            {testAction("omp", "omp")}
            {inline(isFlowFailed(omp.flow) ? "Retry sign-in" : ompStartLabel, startOmp, !omp.installed || anyBusy)}
          </>
        ),
      },
      {
        key: "claude",
        name: "Claude Code",
        icon: <PlugsConnected className="size-5" aria-hidden />,
        statusLabel: claudeStatus.label,
        tone: claudeStatus.tone,
        summary:
          flowOrTestSummary(claude.flow, tests.claude) ??
          (claude.connected
            ? "Claude Code is ready for builds."
            : claude.error ||
              (claude.claudeInstalled ? "Sign in with Claude or add an Anthropic API key." : "Claude Code is not installed on this host.")),
        details: [
          ...codeRows(claude.flow),
          { label: "Mode", value: claudeModeLabel },
          { label: "Account", value: claude.account || "—" },
          { label: "Credentials", value: claude.apiKeySet ? claude.apiKeyMask || "Saved" : claude.oauthPresent ? "Signed in" : claude.ompPresent ? "omp session" : "None", mono: claude.apiKeySet },
          { label: "Claude CLI", value: claude.claudeInstalled ? "Installed" : "Not found" },
        ].slice(0, 4),
        primary: pickPrimary({
          provider: "claude",
          flow: claude.flow,
          connected: claude.connected,
          testFailed: tests.claude?.ok === false,
          connectLabel: claudeKeyMode ? "Update API key" : "Sign in with Claude",
          reconnectLabel: claudeKeyMode ? "Update API key" : claudeReconnectLabel,
          onConnect: claudeKeyMode
            ? () => {
                setClaudeTabDraft("api_key")
                setManage("claude")
              }
            : startClaude,
          connectDisabled: !claudeKeyMode && !claude.claudeInstalled,
          onTest: () => void runTest("claude"),
          testing: busy === "test:claude",
          onManage: openManage("claude"),
          busy: anyBusy,
        }),
        manageTitle: "Claude Code",
        manageDescription: "Choose how Claude Code signs in: Claude OAuth or an Anthropic API key.",
        manage: (
          <AuthManageBody
            title="Claude Code"
            mode={claude.mode}
            apiKeySet={claude.apiKeySet}
            apiKeyMask={claude.apiKeyMask}
            error={claude.error}
            flow={claude.flow}
            tab={claudeTab}
            onTabChange={setClaudeTabDraft}
            oauthLabel="Claude OAuth"
            apiKeyLabel="Anthropic API key"
            oauthDescription={
              claude.oauthPresent
                ? claude.account
                  ? `Signed in via Claude OAuth (${claude.account}).`
                  : "Claude Code OAuth session is active."
                : claude.ompPresent
                  ? "Existing omp Claude session detected on this host."
                  : "Connect Claude Code via Anthropic OAuth for this factory without editing shell config files."
            }
            oauthMeta={
              claude.configDir && (
                <p className="text-muted-foreground truncate font-mono text-[0.6875rem]">CLAUDE_CONFIG_DIR={claude.configDir}</p>
              )
            }
            switchOAuthLabel="Switch to Claude OAuth"
            keyInputId="setup-claude-key"
            keyInputLabel="Anthropic API key"
            keyPlaceholder="sk-ant-..."
            keyValue={claudeKey}
            onKeyChange={setClaudeKey}
            onCancelOAuth={() => void runAction("claude:cancel", "/api/setup/claude/oauth/cancel")}
            onSwitchOAuth={() => void runAction("claude:mode", "/api/setup/claude/mode", { mode: "oauth" })}
            onSaveKey={(e) => void submitClaudeKey(e)}
            disabled={anyBusy}
            testResult={tests.claude}
          />
        ),
        actions: (
          <>
            {testAction("claude", "Claude")}
            {claudeTab === "oauth" &&
              inline(isFlowFailed(claude.flow) ? "Retry sign-in" : claudeReconnectLabel, startClaude, !claude.claudeInstalled || anyBusy)}
          </>
        ),
      },
    ]

    const connectedCount = models.filter((m) => m.tone === "connected").length
    header = (
      <ReadinessHeader
        icon={<PlugsConnected className="size-5" aria-hidden />}
        title={status.needsSetup ? "Finish setup to unlock the factory" : "Your connections are ready"}
        description="GitHub unlocks repository-backed projects and issue imports. Connect at least one AI tool (agy, omp, or Claude Code) to run conversations and builds. Existing terminal logins are detected automatically."
        ready={connectedCount}
        total={models.length}
        countLabel={`${connectedCount} of ${models.length} connected`}
        allReady={!status.needsSetup}
      />
    )
    footnote = status.envFile ? (
      <p className="text-muted-foreground text-xs">
        Host credentials save privately at <code className="font-mono">{status.envFile}</code> (mode 0600) outside worker cages and apply to new conversations immediately.
      </p>
    ) : null
  }

  const active = models.find((m) => m.key === manage)

  return (
    <div className="space-y-4">
      {header}

      <ul className={cn("grid gap-4", compact ? "sm:grid-cols-2" : "sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4")}>
        {models.map((model) => (
          <li key={model.key} className="min-w-0">
            <ConnectionCard model={model} onManage={openManage(model.key)} />
          </li>
        ))}
      </ul>

      {footnote}

      <Dialog
        open={active !== undefined}
        onOpenChange={(next) => {
          if (!next) setManage(null)
        }}
      >
        <DialogPopup containerClassName="max-w-lg gap-5 pb-0">
          {active && (
            <>
              <DialogHeader>
                <DialogTitle>{active.manageTitle}</DialogTitle>
                <DialogDescription>{active.manageDescription}</DialogDescription>
              </DialogHeader>
              <div className="grid max-h-[60vh] gap-4 overflow-y-auto pb-1">{active.manage}</div>
              <DialogFooter>
                {active.actions}
                <DialogClose render={<Button type="button" variant="outline" />}>Done</DialogClose>
              </DialogFooter>
            </>
          )}
        </DialogPopup>
      </Dialog>
    </div>
  )
}

function TeamPrompt() {
  const home = useApp((s) => s.home)
  if (!home || (home.teams?.length ?? 0) > 0) return null
  return (
    <Alert className="mb-4">
      <Buildings aria-hidden />
      <AlertTitle>Next: set up your team</AlertTitle>
      <AlertDescription>
        <p className="text-pretty">A team keeps your projects and the people who work on them together. Name it, then invite people. You can skip this.</p>
        <Button render={<Link to="/welcome/team" />} variant="outline" size="sm" className="mt-2">
          Set up a team
        </Button>
      </AlertDescription>
    </Alert>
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
        description="Everything your projects connect to, in one place."
        actions={
          <Link to="/" className="text-muted-foreground hover:text-foreground text-sm underline-offset-4 hover:underline">
            Back to conversations
          </Link>
        }
      />
      <TeamPrompt />
      <ConnectionsPanel />
    </PageBody>
  )
}
