import { ArrowClockwise, Check, Copy, WarningCircle } from "@phosphor-icons/react"
import { useState, type ReactNode } from "react"
import { Link } from "react-router"

import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { Spinner } from "@/components/optics/spinner"
import { classifyError, type ErrorPhase } from "@/lib/error-guidance"
import { useApp } from "@/lib/store"

export function BusyBanner({ children }: { children: ReactNode }) {
  return (
    <div role="status" className="bg-card text-card-foreground mb-4 flex items-center gap-3 rounded-lg border border-dashed px-3.5 py-3 text-sm">
      <Spinner size="size-4" className="shrink-0" aria-hidden />
      <span className="text-pretty">{children}</span>
    </div>
  )
}

const BARE_EXIT = /^exit status \d+$/i
const MAX_DETAIL_LINES = 40

export function FailedBanner({
  failed,
  lead,
  phase,
  onRetry,
  retryLabel = "Try again",
  retryDisabled = false,
  details,
}: {
  failed: string
  lead?: string
  phase?: ErrorPhase
  onRetry?: () => void
  retryLabel?: string
  retryDisabled?: boolean
  details?: string[]
}) {
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const [copied, setCopied] = useState(false)
  if (!failed) return null
  const cleanDetails = (details ?? []).map((line) => line.trim()).filter(Boolean).slice(-MAX_DETAIL_LINES)
  const hasDetails = cleanDetails.length > 0
  const guidance = classifyError(failed, { phase, isOperator: operator, hasDetails })
  const rawBlock = hasDetails
    ? `${failed}\n\nRecent output:\n${cleanDetails.join("\n")}`
    : BARE_EXIT.test(failed.trim())
      ? `${failed}\n\nNo command output was captured before the process exited.`
      : failed

  const copyDetails = () => {
    void navigator.clipboard?.writeText(rawBlock).then(
      () => {
        setCopied(true)
        setTimeout(() => setCopied(false), 1800)
      },
      () => undefined,
    )
  }

  return (
    <Alert variant="destructive" className="mb-4">
      <WarningCircle aria-hidden />
      <AlertTitle>{lead ?? guidance.title}</AlertTitle>
      <AlertDescription className="text-foreground/90 space-y-2.5">
        <p className="text-pretty">{guidance.summary}</p>
        {guidance.steps.length > 0 && (
          <div className="bg-background/80 rounded-md border px-3 py-2 text-xs">
            <p className="text-foreground font-medium">What to do next</p>
            <ol className="text-muted-foreground mt-1 list-decimal space-y-1 pl-4">
              {guidance.steps.map((step, idx) => (
                <li key={idx} className="text-pretty">
                  {step}
                </li>
              ))}
            </ol>
          </div>
        )}
        {(onRetry || guidance.suggestedLink || guidance.canReload) && (
          <div className="flex flex-wrap items-center gap-2 pt-0.5">
            {onRetry && (
              <Button type="button" size="sm" variant="outline" disabled={retryDisabled} onClick={onRetry}>
                <ArrowClockwise aria-hidden /> {retryLabel}
              </Button>
            )}
            {guidance.suggestedLink && (
              <Button render={<Link to={guidance.suggestedLink.to} />} size="sm" variant="outline">
                {guidance.suggestedLink.label}
              </Button>
            )}
            {guidance.canReload && (
              <Button type="button" size="sm" variant="ghost" onClick={() => location.reload()}>
                Reload page
              </Button>
            )}
          </div>
        )}
        <details className="text-muted-foreground text-xs">
          <summary className="select-none font-medium">Technical details</summary>
          <div className="mt-2 space-y-1.5">
            <pre
              role="region"
              aria-label="Technical error details"
              tabIndex={0}
              className="bg-muted text-foreground focus-visible:outline-ring max-h-48 overflow-auto rounded-md p-2.5 font-mono text-[0.7rem] whitespace-pre-wrap break-words focus-visible:outline-2 focus-visible:outline-offset-2"
            >
              <code>{rawBlock}</code>
            </pre>
            <Button type="button" size="xs" variant="ghost" onClick={copyDetails}>
              {copied ? <Check aria-hidden /> : <Copy aria-hidden />}
              {copied ? "Copied" : "Copy error details"}
            </Button>
          </div>
        </details>
      </AlertDescription>
    </Alert>
  )
}

export function Notice({ children, tone = "default" }: { children: ReactNode; tone?: "default" | "success" }) {
  return (
    <Alert role="status" className={tone === "success" ? "mb-4 border-success/30 bg-success/5" : "mb-4"}>
      <AlertDescription className="text-foreground">{children}</AlertDescription>
    </Alert>
  )
}
