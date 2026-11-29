import type { ReactNode } from "react"

import type { SetupFlow, SetupTestResult } from "@/api/types"

export type AuthTab = "oauth" | "api_key"
export type ProviderName = "github" | "agy" | "omp" | "claude"
export type CardKey = ProviderName | "worker"

/** `waiting` is a sign-in that only a person can finish; `checking` is a test in flight. */
export type CardTone = "connected" | "attention" | "idle" | "checking" | "waiting"

export type DetailRow = { label: string; value: ReactNode; mono?: boolean; title?: string }

export type PrimaryAction = {
  label: string
  ariaLabel?: string
  onClick?: () => void
  href?: string
  disabled?: boolean
  isTest?: boolean
  testing?: boolean
}

/** The kerb on a row's edge: `needs-you` is a step only a person can take, `failed` is a connection that broke. */
export type RowEdge = "needs-you" | "failed" | undefined

export type ConnectionModel = {
  key: CardKey
  name: string
  icon: ReactNode
  tone: CardTone
  statusLabel: string
  summary: string
  details: DetailRow[]
  /** A device-code sign-in in progress, shown on the row so the code is never hidden behind a dialog. */
  signIn?: SetupFlow
  /** The factory cannot run without this (GitHub, or the only AI tool): its connect button is the primary action. */
  required: boolean
  primary: PrimaryAction
  optionsTitle: string
  optionsDescription: string
  options: ReactNode
  /** Extra buttons in the options dialog footer. */
  optionsActions: ReactNode
  /** The quiet button that opens the dialog; `null` when the row's main action already does. */
  optionsLabel?: string | null
}

export function isFlowFailed(flow?: SetupFlow): boolean {
  return flow?.state === "expired" || flow?.state === "failed"
}

export function resolveStatus({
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
  if (flow?.state === "pending") return { tone: "waiting", label: "Waiting for sign-in" }
  if (checking) return { tone: "checking", label: "Checking" }
  if (isFlowFailed(flow) || test?.ok === false || degraded) return { tone: "attention", label: "Needs attention" }
  if (connected) return { tone: "connected", label: "Connected" }
  return { tone: "idle", label: "Not connected" }
}

export function flowOrTestSummary(flow?: SetupFlow, test?: SetupTestResult): string | undefined {
  if (flow?.state === "pending") return flow.message || "Finish sign-in to connect."
  if (isFlowFailed(flow)) return flow?.error || "Sign-in did not finish. Try again."
  if (test?.ok === false) return test.error || "Connection check failed."
  if (test?.ok) return test.message || "Connection verified."
  return undefined
}

export function rowEdge(tone: CardTone): RowEdge {
  if (tone === "attention") return "failed"
  if (tone === "waiting") return "needs-you"
  return undefined
}

export function pickPrimary({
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
