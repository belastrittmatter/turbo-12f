import { cleanup, render, screen } from "@testing-library/react"
import { MemoryRouter } from "react-router"
import { afterEach, expect, test } from "vite-plus/test"

import { FailedBanner } from "@/components/banners"

afterEach(() => {
  cleanup()
})

test("FailedBanner renders captured output lines in Technical details instead of bare exit status", () => {
  render(
    <MemoryRouter>
      <FailedBanner
        failed="exit status 1"
        phase="confirm"
        details={["Worker started: confirm (run 12)", "project-gate: FAIL TestCheckout"]}
      />
    </MemoryRouter>,
  )

  expect(screen.getByText(/Open Technical details below/i)).toBeTruthy()
  const region = screen.getByRole("region", { name: "Technical error details" })
  expect(region.getAttribute("tabindex")).toBe("0")
  expect(region.querySelector("code")?.textContent).toContain("project-gate: FAIL TestCheckout")
})

test("FailedBanner shows a clear fallback note when a failed job captured zero output", () => {
  render(
    <MemoryRouter>
      <FailedBanner failed="exit status 1" phase="ask" details={[]} />
    </MemoryRouter>,
  )

  expect(screen.queryByText(/Open Technical details below/i)).toBeNull()
  const region = screen.getByRole("region", { name: "Technical error details" })
  expect(region.textContent).toContain("No command output was captured before the process exited.")
})

test("FailedBanner tails large captured logs cleanly to 40 lines", () => {
  const lines = Array.from({ length: 80 }, (_, i) => `log-line-${i + 1}`)
  render(
    <MemoryRouter>
      <FailedBanner failed="exit status 1" phase="build" details={lines} />
    </MemoryRouter>,
  )

  const text = screen.getByRole("region", { name: "Technical error details" }).textContent ?? ""
  expect(text).not.toContain("log-line-1\n")
  expect(text).toContain("log-line-41")
  expect(text).toContain("log-line-80")
})
