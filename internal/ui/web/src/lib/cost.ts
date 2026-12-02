import type { CostSource } from "@/api/types"
import { formatUsd } from "@/lib/format"

export function formatCost(usd: number, source: CostSource): string {
  return source === "unreported" ? "Not reported" : formatUsd(usd)
}
