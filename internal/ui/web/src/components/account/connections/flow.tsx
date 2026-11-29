import { ArrowSquareOut, CheckCircle, Key, TerminalWindow, WarningCircle, X } from "@phosphor-icons/react"
import type { FormEvent, ReactNode } from "react"

import type { SetupFlow, SetupTestResult } from "@/api/types"
import type { AuthTab } from "@/components/account/connections/model"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { CopyButton } from "@/components/ui-kit"
import { cn } from "@/lib/utils"

export function CommandCopyBar({ command, className }: { command?: string; className?: string }) {
  if (!command) return null
  return (
    <div className={cn("flex items-center justify-between gap-2 rounded-md border px-2 py-1 font-mono text-[0.75rem]", className)}>
      <span className="min-w-0 truncate">{command}</span>
      <CopyButton text={command} label="Copy sign-in command" />
    </div>
  )
}

export function FlowNotice({ flow, onCancel }: { flow?: SetupFlow; onCancel: () => void }) {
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

export function TestFeedback({ result }: { result?: SetupTestResult }) {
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
          "focus-visible:ring-ring/50 rounded-md px-2.5 py-1.5 text-xs font-medium transition-colors outline-none focus-visible:ring-2",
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
          "focus-visible:ring-ring/50 rounded-md px-2.5 py-1.5 text-xs font-medium transition-colors outline-none focus-visible:ring-2",
          value === "api_key" ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground",
        )}
      >
        {apiKeyLabel}
      </button>
    </div>
  )
}

export function AuthManageBody({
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
