import type { AcceptancePage } from "@/api/types"
import type { Tone } from "@/components/status"

export type CheckRow = AcceptancePage["rows"][number]
export type ResultKind = "pass" | "fail" | "pending"

export function resultTone(result: string): Tone {
  if (result === "tests fail") return "danger"
  if (result === "not checked yet") return "neutral"
  return "success"
}

export const resultKind = (r: CheckRow): ResultKind => {
  const tone = resultTone(r.result)
  return tone === "success" ? "pass" : tone === "danger" ? "fail" : "pending"
}
