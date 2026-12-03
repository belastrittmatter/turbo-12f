import { WarningCircle, FileX, ArrowClockwise } from "@phosphor-icons/react"
import type { ReactNode } from "react"
import { Link } from "react-router"

import { errorReport, type ApiError } from "@/api/client"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Skeleton } from "@/components/optics/skeleton"
import { InfoTip } from "@/components/ui-kit"
import { ReportProblemLink } from "@/components/feedback/feedback-dialog"
import { classifyError } from "@/lib/error-guidance"
import { useApp } from "@/lib/store"
import type { Page } from "@/lib/use-page"
import { cn } from "@/lib/utils"

export function PageHeader({
  title,
  description,
  actions,
  eyebrow,
  className,
}: {
  title: ReactNode
  description?: ReactNode
  actions?: ReactNode
  eyebrow?: ReactNode
  className?: string
}) {
  return (
    <header className={cn("mb-6", className)}>
      <div className="flex flex-wrap items-end justify-between gap-4 pb-5">
        <div className="min-w-0">
          {eyebrow && <div className="text-muted-foreground mb-2 text-sm">{eyebrow}</div>}
          <h1 className="text-3xl leading-[1.1] font-semibold md:text-4xl">{title}</h1>
          {description && <p className="text-muted-foreground mt-2 max-w-3xl text-sm text-pretty">{description}</p>}
        </div>
        {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
      </div>
      <div className="turbo-plum-divider" aria-hidden />
    </header>
  )
}

export function PageBody({ children, narrow = false }: { children: ReactNode; narrow?: boolean }) {
  return <div className={cn("w-full px-4 py-5 md:px-6 xl:px-8", narrow && "mx-auto max-w-4xl")}>{children}</div>
}

export function Section({ title, info, description, children, className, action }: { title: string; info: ReactNode; description?: ReactNode; children: ReactNode; className?: string; action?: ReactNode }) {
  return (
    <section className={className}>
      <div className="mb-4 flex items-end justify-between gap-3">
        <div>
          <div className="flex items-center gap-1.5">
            <h2 className="text-lg font-semibold tracking-tight">{title}</h2>
            <InfoTip label={title}>{info}</InfoTip>
          </div>
          {description && <p className="text-muted-foreground mt-1 text-sm text-pretty">{description}</p>}
        </div>
        {action}
      </div>
      {children}
    </section>
  )
}

export function PageSkeleton({ rows = 3 }: { rows?: number }) {
  return (
    <div className="space-y-4" aria-busy="true" aria-label="Loading">
      <Skeleton className="h-10 w-2/3" />
      {Array.from({ length: rows }, (_, i) => (
        <Skeleton key={i} className="h-24 w-full" />
      ))}
    </div>
  )
}

export function ErrorState({ error, onRetry, title }: { error: ApiError; onRetry?: () => void; title?: string }) {
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const missing = error.status === 404 || error.status === 403
  const guidance = classifyError(error.message, { status: error.status, phase: "load", isOperator: operator })
  const report = errorReport(error)
  return (
    <Empty className="border">
      <EmptyHeader>
        <EmptyMedia variant="icon">{missing ? <FileX /> : <WarningCircle />}</EmptyMedia>
        <EmptyTitle>{title ?? (error.status === 404 ? "Not found" : guidance.title)}</EmptyTitle>
        <EmptyDescription>{guidance.summary}</EmptyDescription>
      </EmptyHeader>
      <EmptyContent className="max-w-md space-y-3 text-left">
        {guidance.steps.length > 0 && (
          <div className="bg-muted/40 w-full rounded-lg border px-3 py-2.5 text-xs">
            <p className="font-medium">What to do next</p>
            <ol className="text-muted-foreground mt-1 list-decimal space-y-1 pl-4">
              {guidance.steps.map((step, i) => (
                <li key={i}>{step}</li>
              ))}
            </ol>
          </div>
        )}
        <div className="flex flex-wrap items-center justify-center gap-2">
          {!missing && onRetry && guidance.canRetry && (
            <Button variant="outline" onClick={onRetry}>
              <ArrowClockwise aria-hidden /> Try again
            </Button>
          )}
          {guidance.suggestedLink && (
            <Button variant="outline" render={<Link to={guidance.suggestedLink.to} />}>
              {guidance.suggestedLink.label}
            </Button>
          )}
          {guidance.canReload && (
            <Button variant="ghost" onClick={() => location.reload()}>
              Reload page
            </Button>
          )}
          <ReportProblemLink detail={report || error.message} />
        </div>
        {(report || (error.message && error.message !== guidance.summary)) && (
          <details className="text-muted-foreground w-full text-xs">
            <summary className="select-none font-medium">Technical details</summary>
            <pre className="bg-muted mt-1.5 overflow-auto rounded-md p-2 font-mono text-[0.7rem] whitespace-pre-wrap break-words">
              {report || error.message}
            </pre>
          </details>
        )}
      </EmptyContent>
    </Empty>
  )
}

export function Loaded<T>({
  page,
  skeleton,
  errorTitle,
  refreshLabel = "The page could not be refreshed",
  children,
}: {
  page: Page<T>
  skeleton?: ReactNode
  errorTitle?: string
  refreshLabel?: string
  children: (data: T) => ReactNode
}) {
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  if (page.data) {
    const refreshGuidance = page.error
      ? classifyError(page.error.message, { status: page.error.status, phase: "load", isOperator: operator })
      : null
    const report = page.error ? errorReport(page.error) || page.error.message : ""
    return (
      <>
        {page.error && refreshGuidance && (
          <Alert variant="destructive" className="mb-4">
            <WarningCircle aria-hidden />
            <AlertTitle>{refreshLabel}: {page.error.message}</AlertTitle>
            <AlertDescription className="text-foreground/90 space-y-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span>{refreshGuidance.steps[0] || refreshGuidance.summary}</span>
                <div className="flex items-center gap-2">
                  {refreshGuidance.canRetry && (
                    <Button type="button" variant="outline" size="sm" onClick={page.refetch}>
                      <ArrowClockwise aria-hidden /> Try again
                    </Button>
                  )}
                  {refreshGuidance.canReload && (
                    <Button type="button" variant="ghost" size="sm" onClick={() => location.reload()}>
                      Reload
                    </Button>
                  )}
                  <ReportProblemLink detail={report} />
                </div>
              </div>
              <details className="text-muted-foreground text-xs">
                <summary className="select-none">Technical details</summary>
                <pre className="mt-1 font-mono text-[0.7rem] whitespace-pre-wrap break-words">{report}</pre>
              </details>
            </AlertDescription>
          </Alert>
        )}
        {children(page.data)}
      </>
    )
  }
  if (page.error) return <ErrorState error={page.error} onRetry={page.refetch} title={errorTitle} />
  return <>{skeleton ?? <PageSkeleton />}</>
}
