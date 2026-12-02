import { cleanup, render, screen } from "@testing-library/react"
import { afterEach, expect, test } from "vite-plus/test"

import type { ScorecardPage } from "@/api/types"
import { DatabaseUsage, formatTransfer, transferTone } from "@/components/account/usage-sections"
import { toneClasses } from "@/components/status"

afterEach(cleanup)

const LIMIT = 5_000_000_000

function page(database: ScorecardPage["database"]): ScorecardPage {
  return { database } as ScorecardPage
}

test("the month's colour is the server's level: amber from 60 %, red from 85 %", () => {
  expect(transferTone("ok")).toBeUndefined()
  expect(transferTone("warn")).toBe(toneClasses.warn.text)
  expect(transferTone("critical")).toBe(toneClasses.danger.text)
})

test("the tile colours the month's number, not today's, and says who counted", () => {
  render(<DatabaseUsage d={page({ todayBytes: 4_000_000_000, monthBytes: 4_600_000_000, monthLimitBytes: LIMIT, todayCalls: 1234, source: "neon", level: "critical" })} />)
  const month = screen.getByText("4.6 GB")
  expect(month.className).toContain(toneClasses.danger.text)
  expect(screen.getByText("92% of 5.0 GB, Neon's count")).toBeTruthy()
  expect(screen.getByText("4.0 GB").className).not.toContain(toneClasses.danger.text)
  expect(screen.getByText("1,234")).toBeTruthy()
})

test("a month in the amber band is amber and says the factory counted it when Neon's own figure is not configured", () => {
  render(<DatabaseUsage d={page({ todayBytes: 1_000_000, monthBytes: 3_200_000_000, monthLimitBytes: LIMIT, todayCalls: 5, source: "measured", level: "warn" })} />)
  expect(screen.getByText("3.2 GB").className).toContain(toneClasses.warn.text)
  expect(screen.getByText("64% of 5.0 GB, counted by the factory")).toBeTruthy()
})

test("nothing measured yet is a dash, never a zero", () => {
  render(<DatabaseUsage d={page(undefined)} />)
  expect(screen.getAllByText("—")).toHaveLength(3)
  expect(screen.queryByText(/\b0 B\b/)).toBeNull()
})

test("transfer is counted in thousands, like the plan", () => {
  expect(formatTransfer(999)).toBe("999 B")
  expect(formatTransfer(256_000)).toBe("256 KB")
  expect(formatTransfer(13_700_000)).toBe("13.7 MB")
  expect(formatTransfer(5_000_000_000)).toBe("5.0 GB")
})
