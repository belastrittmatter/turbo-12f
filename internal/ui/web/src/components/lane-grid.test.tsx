import { cleanup, render, screen } from "@testing-library/react"
import { afterEach, expect, test } from "vite-plus/test"

import { ModelUseTable } from "@/components/lane-grid"

afterEach(() => {
  cleanup()
})

test("ModelUseTable renders separate model and reasoning columns consistently", () => {
  render(
    <ModelUseTable
      roles={[
        {
          role: "analyzer",
          runs: 2,
          tokens: 1000,
          usd: 0,
          seconds: 12,
          models: [{ harness: "agy", model: "gemini-4-neon", thinking: "medium", runs: 2, tokens: 1000, usd: 0, seconds: 12 }],
        },
        {
          role: "engineer",
          runs: 1,
          tokens: 500,
          usd: 0,
          seconds: 8,
          models: [{ harness: "agy", model: "gemini-4-neon", thinking: "high", runs: 1, tokens: 500, usd: 0, seconds: 8 }],
        },
      ]}
    />,
  )

  expect(screen.getAllByText("gemini-4-neon")).toHaveLength(2)
  expect(screen.getByText("Medium")).toBeTruthy()
  expect(screen.getByText("High")).toBeTruthy()
  expect(screen.queryByText(/default effort/i)).toBeNull()
})
