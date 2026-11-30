import { cleanup, render, screen } from "@testing-library/react"
import { afterEach, expect, test } from "vite-plus/test"

import { ReplyStamp } from "@/components/conversation/reply-stamp"
import { formatStampFull } from "@/lib/format"

afterEach(cleanup)

const now = Math.floor(Date.now() / 1000)

test("shows when the reply came and how long it took, with the full date on hover", () => {
  const { container } = render(<ReplyStamp ts={now} took={80} />)
  expect(container.textContent).toMatch(/^ · \d{2}:\d{2} · took 1m 20s$/)
  expect(container.querySelector("time")?.getAttribute("title")).toBe(formatStampFull(now))
  expect(container.firstElementChild?.className).toContain("tabular-nums")
  expect(container.firstElementChild?.className).not.toContain("font-mono")
})

test("hides the duration when it is unknown", () => {
  const { container } = render(<ReplyStamp ts={now} />)
  expect(container.textContent).toMatch(/^ · \d{2}:\d{2}$/)
  expect(container.textContent).not.toContain("took")
})

test("shows only the duration when the time is unknown, and nothing when neither is known", () => {
  const { container, rerender } = render(<ReplyStamp ts={0} took={45} />)
  expect(container.textContent).toBe(" · took 45s")
  rerender(<ReplyStamp ts={0} took={0} />)
  expect(container.textContent).toBe("")
  expect(screen.queryByText(/took/)).toBeNull()
})
