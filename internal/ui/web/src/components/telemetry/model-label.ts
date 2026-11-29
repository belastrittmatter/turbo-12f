import { formatModelName, harnessLabel } from "@/components/agent-tile"
import { formatReasoning } from "@/lib/reasoning"

export function modelLabel(m: { harness: string; model: string; thinking: string }): string {
  const name = [harnessLabel(m.harness), m.model ? formatModelName(m.model) : "Default model"].filter(Boolean).join(" ")
  return m.thinking ? `${name} (${formatReasoning(m.thinking)})` : name
}
