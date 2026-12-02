import { ArrowClockwise, House, WarningOctagon } from "@phosphor-icons/react"
import { Component, type ErrorInfo, type ReactNode } from "react"

import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { ReportProblemLink } from "@/components/feedback/feedback-dialog"

type Props = {
  children: ReactNode
}

type State = {
  error: Error | null
}

export class ErrorBoundary extends Component<Props, State> {
  state: State = { error: null }

  static getDerivedStateFromError(error: Error): State {
    return { error }
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error("Factory UI render error:", error, info.componentStack)
  }

  render() {
    if (!this.state.error) return this.props.children
    const message = this.state.error.message || "Unexpected rendering error"
    return (
      <div className="mx-auto flex min-h-[24rem] w-full max-w-xl items-center justify-center p-6">
        <Card className="w-full gap-4 p-6" role="alert">
          <div className="flex items-start gap-3">
            <span className="bg-destructive/10 text-destructive grid size-9 shrink-0 place-items-center rounded-full">
              <WarningOctagon className="size-5" weight="fill" aria-hidden />
            </span>
            <div className="min-w-0 flex-1 space-y-1">
              <h2 className="text-base font-semibold">Something broke on this screen</h2>
              <p className="text-muted-foreground text-sm text-pretty">
                The page hit an unexpected UI error. Your conversation data on the server is safe.
              </p>
            </div>
          </div>
          <div className="bg-muted/40 space-y-1.5 rounded-lg border p-3 text-xs">
            <p className="font-medium">What to do next</p>
            <ol className="text-muted-foreground list-decimal space-y-1 pl-4">
              <li>Reload the page to restore a clean view.</li>
              <li>If it keeps happening, return to Conversations and reopen this item.</li>
            </ol>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button type="button" size="sm" onClick={() => location.reload()}>
              <ArrowClockwise aria-hidden /> Reload page
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                this.setState({ error: null })
                window.location.assign("/")
              }}
            >
              <House aria-hidden /> Back to conversations
            </Button>
            <ReportProblemLink detail={message} />
          </div>
          <details className="text-muted-foreground text-xs">
            <summary className="select-none font-medium">Technical details</summary>
            <pre className="bg-muted mt-2 max-h-40 overflow-auto rounded-md p-2 font-mono text-[0.7rem] whitespace-pre-wrap break-words">
              {message}
            </pre>
          </details>
        </Card>
      </div>
    )
  }
}
