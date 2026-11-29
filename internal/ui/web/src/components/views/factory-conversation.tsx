import { Heartbeat, WarningOctagon } from "@phosphor-icons/react"

import type { MetricGroup, OverviewPage, TimelineSpan } from "@/api/types"
import { Tile } from "@/components/ui-kit"
import { FailingSpans, HealthTable, PanelState } from "@/components/views/factory-panels"
import { useTimeline } from "@/components/views/use-view-data"
import type { FactoryLayout } from "@/lib/persona"

const tips = {
  health: "How often each harness and model's tool calls failed on this conversation. Time, cost and waits are in the tiles below.",
  failures: "Runs where a tool call failed or the run ended in an error.",
}

export function groupSpans(spans: TimelineSpan[], key: (s: TimelineSpan) => string, now: number): MetricGroup[] {
  const by: Record<string, MetricGroup> = {}
  for (const s of spans) {
    const k = key(s)
    const g = (by[k] ??= { key: k, spans: 0, seconds: 0, tokens: 0, costUsd: 0, toolCalls: 0, toolFailures: 0 })
    g.spans++
    g.seconds += Math.max(0, ((s.endMs ?? now) - s.startMs) / 1000)
    g.tokens += s.tokensIn + s.tokensOut
    g.costUsd += s.costUsd
    g.toolCalls += s.toolCalls
    g.toolFailures += s.toolFailures
  }
  return Object.values(by)
}

/**
 * What the factory view adds for one persona. Cost, time, waits and the model table already have their own tiles
 * (Spend, Models, the agent timeline), so the panels here hold only failures, which nothing else shows.
 * A project lead needs nothing beyond the shared tiles.
 */
export function FactoryConversationPanels({ layout, id }: { layout: FactoryLayout; id: string; d: OverviewPage }) {
  const timeline = useTimeline(id)
  if (layout === "lead") return null
  const now = Date.now()
  return (
    <div className="mb-4 grid gap-4 xl:grid-cols-2">
      {layout === "operator" && (
        <Tile id="conv-op-health" info={tips.health} title="Harness and model health" icon={<Heartbeat aria-hidden />}>
          <PanelState page={timeline}>
            {(t) => (
              <div className="space-y-5">
                <HealthTable compact groups={groupSpans(t.spans, (s) => s.harness, now)} label="Harness" empty="No agent runs recorded yet." />
                <HealthTable compact groups={groupSpans(t.spans, (s) => (s.model ? `${s.harness}/${s.model}` : s.harness), now)} label="Model" empty="No model runs recorded yet." />
              </div>
            )}
          </PanelState>
        </Tile>
      )}
      <Tile id="conv-failures" info={tips.failures} title="Failing runs" icon={<WarningOctagon aria-hidden />} className={layout === "checks" ? "xl:col-span-2" : undefined}>
        <PanelState page={timeline}>{(t) => <FailingSpans spans={t.spans} none="No failed runs or tool calls." />}</PanelState>
      </Tile>
    </div>
  )
}
