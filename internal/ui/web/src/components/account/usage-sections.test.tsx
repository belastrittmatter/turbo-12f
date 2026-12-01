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

test("the month turns amber at 70 % of the plan and red at 90 %", () => {
  expect(transferTone(0.69 * LIMIT, LIMIT)).toBeUndefined()
  expect(transferTone(0.7 * LIMIT, LIMIT)).toBe(toneClasses.warn.text)
  expect(transferTone(0.89 * LIMIT, LIMIT)).toBe(toneClasses.warn.text)
  expect(transferTone(0.9 * LIMIT, LIMIT)).toBe(toneClasses.danger.text)
  expect(transferTone(1.4 * LIMIT, LIMIT)).toBe(toneClasses.danger.text)
  expect(transferTone(LIMIT, 0)).toBeUndefined()
})

test("the tile colours the month's number, not today's", () => {
  render(<DatabaseUsage d={page({ todayBytes: 4_000_000_000, monthBytes: 4_600_000_000, monthLimitBytes: LIMIT, todayCalls: 1234 })} />)
  const month = screen.getByText("4.6 GB")
  expect(month.className).toContain(toneClasses.danger.text)
  expect(screen.getByText("92% of 5.0 GB")).toBeTruthy()
  expect(screen.getByText("4.0 GB").className).not.toContain(toneClasses.danger.text)
  expect(screen.getByText("1,234")).toBeTruthy()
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
