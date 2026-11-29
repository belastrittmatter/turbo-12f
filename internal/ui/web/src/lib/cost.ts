import type { CostSource } from "@/api/types"
import { formatUsd } from "@/lib/format"

/** A dollar figure, or an honest "Not reported" when the tools that ran never said what they cost. */
export function formatCost(usd: number, source: CostSource): string {
  return source === "unreported" ? "Not reported" : formatUsd(usd)
}
