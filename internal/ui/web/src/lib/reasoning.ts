export const reasoningLabel: Record<string, string> = {
  off: "Off",
  minimal: "Minimal",
  low: "Low",
  medium: "Medium",
  high: "High",
  xhigh: "Extra high",
  max: "Max",
  auto: "Auto",
}

export function formatReasoning(level: string): string {
  if (reasoningLabel[level]) return reasoningLabel[level]
  if (!level) return ""
  return level.charAt(0).toUpperCase() + level.slice(1)
}
