import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { ShotImage } from "./shot"

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const finding = 'post-page at 375x812 after "a customer opens the post page at /posts/sourdough-saturday" (BLOG-SC-002) looks different from staging'

test("a screenshot the server does not have shows a calm stand-in, not the finding as alt text", async () => {
  const fetchMock = vi.fn().mockResolvedValue({ ok: false, status: 404 })
  vi.stubGlobal("fetch", fetchMock)
  render(<ShotImage src="/api/c/r-1/evidence/0001-after.png" alt="post-page at 375 × 812, after" />)
  fireEvent.error(screen.getByRole("img", { name: "post-page at 375 × 812, after" }))

  expect(await screen.findByText("Screenshot not available")).toBeTruthy()
  await waitFor(() => expect(screen.getByText("The run did not save this screenshot.")).toBeTruthy())
  expect(fetchMock).toHaveBeenCalledWith("/api/c/r-1/evidence/0001-after.png", expect.objectContaining({ method: "HEAD" }))
  expect(document.querySelector("img")).toBeNull()
  expect(document.body.textContent).not.toContain(finding)
})

test("a file the server has but the browser cannot read says so", async () => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: true, status: 200 }))
  render(<ShotImage src="/api/c/r-1/evidence/0001-after.png" alt="home, after" />)
  fireEvent.error(screen.getByRole("img", { name: "home, after" }))
  expect(await screen.findByText("The saved file is not a readable image.")).toBeTruthy()
})

test("a new source gets a new try", async () => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: false, status: 404 }))
  const { rerender } = render(<ShotImage src="/a.png" alt="one" />)
  fireEvent.error(screen.getByRole("img", { name: "one" }))
  await screen.findByText("Screenshot not available")
  rerender(<ShotImage src="/b.png" alt="two" />)
  expect(screen.getByRole("img", { name: "two" }).tagName).toBe("IMG")
})
