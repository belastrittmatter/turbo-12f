import { ArrowClockwise, Buildings, CheckCircle, CloudCheck, GithubLogo, PlugsConnected, ShieldSlash, Sparkle, TerminalWindow, WarningCircle } from "@phosphor-icons/react"
import { useEffect, useState, type FormEvent, type ReactNode } from "react"
import { Link } from "react-router"

import { ApiError, api } from "@/api/client"
import type { SetupStatus, SetupTestResult } from "@/api/types"
import { AuthManageBody, CommandCopyBar, FlowNotice, TestFeedback } from "@/components/account/connections/flow"
import { cloudHeadline, localHeadline } from "@/components/account/connections/headline"
import {
  flowOrTestSummary,
  isFlowFailed,
  pickPrimary,
  resolveStatus,
  type AuthTab,
  type CardKey,
  type ConnectionModel,
  type PrimaryAction,
  type ProviderName,
} from "@/components/account/connections/model"
import { ConnectionRow } from "@/components/account/connections/row"
import { EvidenceHeadline, Rows } from "@/components/evidence/frame"
import { ErrorState, PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { ViewSwitch, useDetailed } from "@/components/view-switch"
import { readCache, writeCache } from "@/lib/cache"
import { useApp } from "@/lib/store"
import { cn } from "@/lib/utils"

/** `compact` is the onboarding embed: it keeps every row folded, whatever the page's level of detail. */
export function ConnectionsPanel({ compact = false }: { compact?: boolean }) {
  const detailed = useDetailed() && !compact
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
      <ArrowClockwise className={cn(busy === `test:${p}` && "motion-safe:animate-spin")} aria-hidden />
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

  let models: ConnectionModel[]
  let header: ReactNode
  let footnote: ReactNode = null

  if (status.cloud?.enabled) {
    const cloud = status.cloud
    const owner = cloud.githubOwner || status.github.login || "cone-labs"
    const oauthRefreshCmd = `./scripts/cloud-setup.sh --agy-oauth ${owner}`
    const checklist = [
      { label: "GitHub token (GITHUB_TOKEN or T12_GH_TOKEN)", ready: status.github.connected },
      { label: `State repository: ${cloud.stateRepo || "not set"} on ${cloud.stateBranch || "main"}`, ready: Boolean(cloud.stateRepo) },
      { label: `Actions worker: ${cloud.workflowRepo || "not set"}/${cloud.workflowFile || "t12-worker.yml"}`, ready: cloud.workerReady },
      { label: `agy sign-in: ${status.agy.mode === "oauth" ? "AGY_OAUTH_TOKEN_B64" : status.agy.mode === "api_key" ? "GEMINI_API_KEY" : "not set"}`, ready: status.agy.connected },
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
        required: true,
        optionsLabel: "Setup notes",
        primary: cloudTest("github"),
        optionsTitle: "GitHub & state",
        optionsDescription: "Repository access and the state repository used by the cloud factory.",
        options: (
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
        optionsActions: testAction("github", "GitHub"),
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
        ],
        required: true,
        optionsLabel: null,
        primary: { label: "View checklist", onClick: openManage("worker") },
        optionsTitle: "Cloud worker",
        optionsDescription: "GitHub Actions execution and environment health.",
        options: (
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
        optionsActions: null,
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
        required: !status.agy.connected,
        optionsLabel: "Setup notes",
        primary: cloudTest("agy"),
        optionsTitle: "agy",
        optionsDescription: "Google OAuth on GitHub Actions or a Gemini API key.",
        options: (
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
        optionsActions: testAction("agy", "agy"),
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
        required: false,
        optionsLabel: "Setup notes",
        primary: cloudTest("claude"),
        optionsTitle: "Claude",
        optionsDescription: "Anthropic API key for builds and fallback models.",
        options: (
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
        optionsActions: testAction("claude", "Claude"),
      },
    ]

    header = (
      <EvidenceHeadline
        {...cloudHeadline({ ready: readyCount, total: checklist.length, allReady })}
        action={
          <Button type="button" variant="outline" disabled={anyBusy} onClick={() => void runAllTests()}>
            <ArrowClockwise className={cn(busy === "test:all" && "motion-safe:animate-spin")} aria-hidden />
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

    const noAi = !agy.connected && !omp.connected && !claude.connected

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
          { label: "Account", value: gh.connected && gh.login ? `@${gh.login}` : "Not signed in", mono: gh.connected },
          { label: "Repositories", value: gh.connected ? `${gh.repoCount ?? 0}${gh.repoCountTruncated ? "+" : ""}` : "—" },
          { label: "GitHub CLI", value: gh.installed ? "Installed" : "Not found" },
        ],
        signIn: gh.flow,
        required: true,
        primary: pickPrimary({
          provider: "github",
          flow: gh.flow,
          connected: gh.connected,
          testFailed: tests.github?.ok === false,
          connectLabel: "Connect GitHub",
          reconnectLabel: "Reconnect GitHub",
          onConnect: startGitHub,
          connectDisabled: !gh.installed,
          onTest: () => void runTest("github"),
          testing: busy === "test:github",
          onManage: openManage("github"),
          busy: anyBusy,
        }),
        optionsTitle: "GitHub",
        optionsDescription: "Sign in so projects can use your repositories, issues and branches.",
        options: (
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
        optionsActions: (
          <>
            {testAction("github", "GitHub")}
            {inline(
              isFlowFailed(gh.flow) ? "Retry sign-in" : gh.connected ? "Reconnect GitHub" : "Connect GitHub",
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
          { label: "Mode", value: agyKeyMode ? "API key" : agy.mode === "oauth" ? "Google OAuth" : "Not set" },
          { label: "Credentials", value: agy.apiKeySet ? agy.apiKeyMask || "Saved" : agy.oauthPresent ? "Token files found" : "None", mono: agy.apiKeySet },
          { label: "Endpoint", value: agy.baseUrl || "Default", mono: Boolean(agy.baseUrl) },
          { label: "agy CLI", value: agy.installed ? "Installed" : "Not found" },
        ],
        signIn: agy.flow,
        required: noAi,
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
        optionsTitle: "agy",
        optionsDescription: "Choose how agy signs in: Google OAuth or a Gemini API key.",
        options: (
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
        optionsActions: (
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
          { label: "Profile", value: omp.profile, mono: true },
          { label: "Credentials", value: omp.authPresent || omp.connected ? "Found" : "Missing" },
          { label: "omp CLI", value: omp.installed ? "Installed" : "Not found" },
        ],
        signIn: omp.flow,
        required: noAi,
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
        optionsTitle: "omp",
        optionsDescription: "Pick the omp profile and sign in on this host.",
        options: (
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
        optionsActions: (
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
          { label: "Mode", value: claudeModeLabel },
          { label: "Account", value: claude.account || "—" },
          { label: "Credentials", value: claude.apiKeySet ? claude.apiKeyMask || "Saved" : claude.oauthPresent ? "Signed in" : claude.ompPresent ? "omp session" : "None", mono: claude.apiKeySet },
          { label: "Claude CLI", value: claude.claudeInstalled ? "Installed" : "Not found" },
        ],
        signIn: claude.flow,
        required: noAi,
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
        optionsTitle: "Claude Code",
        optionsDescription: "Choose how Claude Code signs in: Claude OAuth or an Anthropic API key.",
        options: (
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
        optionsActions: (
          <>
            {testAction("claude", "Claude")}
            {claudeTab === "oauth" &&
              inline(isFlowFailed(claude.flow) ? "Retry sign-in" : claudeReconnectLabel, startClaude, !claude.claudeInstalled || anyBusy)}
          </>
        ),
      },
    ]

    const broken = models.filter((m) => m.tone === "attention").map((m) => m.name)
    const tools = models.filter((m) => m.key !== "github" && m.tone === "connected").map((m) => m.name)
    header = <EvidenceHeadline {...localHeadline({ github: gh.connected, tools, broken })} />
    footnote = (
      <p className="text-muted-foreground text-xs text-pretty">
        Sign-ins already done in a terminal on this host are detected automatically.
        {status.envFile && (
          <>
            {" "}
            Credentials you save here are kept privately in <code className="font-mono">{status.envFile}</code> (mode 0600), outside worker cages, and apply to new conversations immediately.
          </>
        )}
      </p>
    )
  }

  const active = models.find((m) => m.key === manage)

  return (
    <div className="space-y-4">
      {header}

      <Rows label="Connections">
        {models.map((model) => (
          <ConnectionRow key={model.key} model={model} detailed={detailed} onOptions={openManage(model.key)} />
        ))}
      </Rows>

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
                <DialogTitle>{active.optionsTitle}</DialogTitle>
                <DialogDescription>{active.optionsDescription}</DialogDescription>
              </DialogHeader>
              <div className="grid max-h-[60vh] gap-4 overflow-y-auto pb-1">{active.options}</div>
              <DialogFooter>
                {active.optionsActions}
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
    <Alert className="mt-6">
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
        actions={<ViewSwitch />}
      />
      <ConnectionsPanel />
      <TeamPrompt />
    </PageBody>
  )
}
