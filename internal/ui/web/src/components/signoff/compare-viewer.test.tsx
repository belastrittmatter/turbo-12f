import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { useState } from "react"
import { MemoryRouter } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import { annotatedShot } from "./annotate"
import { CompareViewer } from "./compare-viewer"
import type { Pair } from "./pairs"
import { usePins } from "./pins"

vi.mock("./annotate", () => ({
  annotatedShot: vi.fn(async (_src: string, _pins: unknown, name: string) => new File(["png"], `${name}.png`, { type: "image/png" })),
}))

const pairs: Pair[] = [
  { what: "home at 375x812", before: "b1.png", after: "a1.png", predicted: true, screen: "home", width: 375, height: 812 },
  {
    what: 'about at 1280x800 after "opens about" (SC-1) looks different from staging, and the plan did not predict it',
    before: "b2.png",
    after: "a2.png",
    predicted: false,
    screen: "about",
    width: 1280,
    height: 800,
  },
]

function Host({ project = "shop", onClose = () => {} }: { project?: string; onClose?: () => void }) {
  const pins = usePins()
  const [index, setIndex] = useState(0)
  return <CompareViewer id="r-1" project={project} pairs={pairs} index={index} pins={pins} onIndex={setIndex} onClose={onClose} />
}

const natural = { w: 800, h: 600 }
beforeEach(() => {
  Object.defineProperty(HTMLImageElement.prototype, "naturalWidth", { configurable: true, get: () => natural.w })
  Object.defineProperty(HTMLImageElement.prototype, "naturalHeight", { configurable: true, get: () => natural.h })
  HTMLElement.prototype.setPointerCapture = vi.fn()
  HTMLElement.prototype.hasPointerCapture = vi.fn(() => true)
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

async function open(project?: string, onClose?: () => void) {
  render(
    <MemoryRouter>
      <Host project={project} onClose={onClose} />
    </MemoryRouter>,
  )
  for (const img of screen.getAllByRole("img")) fireEvent.load(img)
  await act(async () => {})
}

const zoom = () => screen.getByLabelText("Zoom level").textContent

/** A click on a pane: press and release without moving. */
function clickAt(pane: Element, x: number, y: number) {
  fireEvent.pointerDown(pane, { pointerId: 1, pointerType: "mouse", button: 0, clientX: x, clientY: y })
  fireEvent.pointerUp(pane, { pointerId: 1, pointerType: "mouse", button: 0, clientX: x, clientY: y })
}
const panes = () => screen.getAllByRole("img").map((i) => i.closest(".touch-none")!)

test("zoom answers + - 0 1 and the buttons, and Fit and 100% say which one is on", async () => {
  await open()
  expect(zoom()).toBe("100%")
  const dialog = screen.getByRole("dialog")
  fireEvent.keyDown(dialog, { key: "+" })
  expect(zoom()).toBe("125%")
  fireEvent.keyDown(dialog, { key: "-" })
  fireEvent.keyDown(dialog, { key: "-" })
  expect(zoom()).toBe("80%")
  fireEvent.keyDown(dialog, { key: "1" })
  expect(screen.getByRole("button", { name: "100%" }).getAttribute("aria-pressed")).toBe("true")
  fireEvent.keyDown(dialog, { key: "0" })
  expect(screen.getByRole("button", { name: "Fit" }).getAttribute("aria-pressed")).toBe("true")
})

test("ctrl+wheel zooms and the plain wheel pans, and both screenshots follow", async () => {
  await open()
  const [left, right] = panes()
  const place = (p: Element) => p.querySelector<HTMLElement>("div.origin-top-left")!.style.transform
  expect(place(left!)).toBe(place(right!))
  fireEvent.wheel(left!, { deltaY: -100, ctrlKey: true, clientX: 200, clientY: 100 })
  expect(Number.parseInt(zoom()!)).toBeGreaterThan(100)
  const zoomed = place(left!)
  fireEvent.wheel(left!, { deltaY: 40, deltaX: 0 })
  expect(place(left!)).not.toBe(zoomed)
  expect(place(right!)).toBe(place(left!))
})

test("with Comment on, a click drops a pin at that point of the screenshot and the note is kept", async () => {
  await open()
  const dialog = screen.getByRole("dialog")
  fireEvent.keyDown(dialog, { key: "c" })
  const [, after] = panes()
  clickAt(after!, 300, 250)
  const note = await screen.findByRole("textbox", { name: "Comment" })
  fireEvent.change(note, { target: { value: "Button is cut off" } })
  fireEvent.click(screen.getByRole("button", { name: "Add comment" }))
  const row = screen.getByRole("button", { name: "Show comment 1 on the after screenshot" })
  expect(row.textContent).toContain("Button is cut off")
  expect(screen.getByRole("button", { name: "Comment 1: Button is cut off" })).toBeTruthy()
  expect(row.textContent).toContain("After · 200, 200")
})

test("a click outside the screenshot, or with Comment off, drops nothing", async () => {
  await open()
  const [, after] = panes()
  clickAt(after!, 300, 250)
  expect(screen.queryByRole("textbox", { name: "Comment" })).toBeNull()
  fireEvent.keyDown(screen.getByRole("dialog"), { key: "c" })
  clickAt(after!, 5, 5)
  expect(screen.queryByRole("textbox", { name: "Comment" })).toBeNull()
})

test("Create issue sends the ticked comments, with the screen, viewport, notes and the marked screenshot, to the board", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true, issue: { number: 7, github: { number: 41, repository: "acme/shop", url: "https://github.com/acme/shop/issues/41" } }, notes: [], warnings: [] } as never)
  await open()
  fireEvent.keyDown(screen.getByRole("dialog"), { key: "c" })
  const [before, after] = panes()
  for (const [pane, note] of [
    [after!, "Heading is too small"],
    [before!, "Where is the nav?"],
  ] as const) {
    clickAt(pane, 300, 250)
    fireEvent.change(await screen.findByRole("textbox", { name: "Comment" }), { target: { value: note } })
    fireEvent.click(screen.getByRole("button", { name: "Add comment" }))
  }
  fireEvent.click(screen.getByRole("checkbox", { name: "Include comment 2 in the issue" }))
  fireEvent.click(screen.getByRole("button", { name: "Create issue" }))
  const form = screen.getByRole("form", { name: "New issue" })
  expect((within(form).getByRole("textbox", { name: "Issue title" }) as HTMLInputElement).value).toBe("home at 375 × 812: Heading is too small")
  fireEvent.click(within(form).getByRole("button", { name: "Create issue" }))

  await waitFor(() => expect(post).toHaveBeenCalled())
  const [path, body] = post.mock.calls[0]! as [string, FormData]
  expect(path).toBe("/api/p/shop/board/issues")
  expect(body.get("title")).toBe("home at 375 × 812: Heading is too small")
  expect(body.get("kind")).toBe("feedback")
  const text = String(body.get("body"))
  expect(text).toContain("**Screen:** home")
  expect(text).toContain("**Viewport:** 375 × 812")
  expect(text).toContain("1. Heading is too small")
  expect(text).not.toContain("Where is the nav?")
  expect(text).toContain("/api/c/r-1/evidence/a1.png")
  expect(body.getAll("images").map((f) => (f as File).name)).toEqual(["home-at-375-812-after.png"])
  expect(await screen.findByText("Issue #41 opened in acme/shop.")).toBeTruthy()
  expect(screen.getByRole("link", { name: "Issue #41" }).getAttribute("href")).toBe("https://github.com/acme/shop/issues/41")
})

test("an API refusal is shown in the form and keeps the comments", async () => {
  vi.spyOn(api, "post").mockRejectedValue(new ApiError(403, "only the project's team and its clients file tickets"))
  await open()
  fireEvent.keyDown(screen.getByRole("dialog"), { key: "c" })
  clickAt(panes()[1]!, 300, 250)
  fireEvent.change(await screen.findByRole("textbox", { name: "Comment" }), { target: { value: "Fix this" } })
  fireEvent.click(screen.getByRole("button", { name: "Add comment" }))
  fireEvent.click(screen.getByRole("button", { name: "Create issue" }))
  fireEvent.click(within(screen.getByRole("form", { name: "New issue" })).getByRole("button", { name: "Create issue" }))
  expect((await screen.findByRole("alert")).textContent).toBe("only the project's team and its clients file tickets")
  expect(screen.getByRole("button", { name: "Show comment 1 on the after screenshot" })).toBeTruthy()
})

test("a screenshot that is missing shows the stand-in in its pane and the slider asks for both", async () => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: false, status: 404 }))
  await open()
  fireEvent.error(screen.getByRole("img", { name: "home at 375 × 812, after" }))
  expect(await screen.findByText("Screenshot not available")).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: "Slider" }))
  expect(screen.getByText("The slider needs both screenshots.")).toBeTruthy()
  expect(screen.queryByRole("slider")).toBeNull()
  vi.unstubAllGlobals()
})

test("the slider moves with the arrow keys and Escape closes one layer at a time", async () => {
  const onClose = vi.fn()
  await open("shop", onClose)
  const dialog = screen.getByRole("dialog")
  fireEvent.click(screen.getByRole("button", { name: "Slider" }))
  const handle = screen.getByRole("slider", { name: "Reveal before and after" })
  fireEvent.keyDown(handle, { key: "ArrowRight" })
  expect(handle.getAttribute("aria-valuenow")).toBe("52")
  fireEvent.keyDown(handle, { key: "End" })
  expect(handle.getAttribute("aria-valuenow")).toBe("100")

  fireEvent.keyDown(dialog, { key: "c" })
  fireEvent.keyDown(dialog, { key: "Escape" })
  expect(onClose).not.toHaveBeenCalled()
  fireEvent.keyDown(dialog, { key: "Escape" })
  expect(onClose).toHaveBeenCalledTimes(1)
})

test("the viewer is a labelled modal and the finding is behind its own button", async () => {
  cleanup()
  render(
    <MemoryRouter>
      <CompareViewer id="r-1" project="" pairs={pairs} index={1} pins={{ of: () => [], count: () => 0, add: () => {}, remove: () => {}, filed: () => {} }} onIndex={() => {}} onClose={() => {}} />
    </MemoryRouter>,
  )
  expect(screen.getByRole("dialog", { name: "Compare before and after: about at 1,280 × 800" }).getAttribute("aria-modal")).toBe("true")
  expect(screen.getByRole("button", { name: "What the check said" })).toBeTruthy()
  expect(screen.getByRole("img", { name: "about at 1,280 × 800, before" })).toBeTruthy()
})

async function addPin(pane: Element, note: string) {
  clickAt(pane, 300, 250)
  fireEvent.change(await screen.findByRole("textbox", { name: "Comment" }), { target: { value: note } })
  fireEvent.click(screen.getByRole("button", { name: "Add comment" }))
}

test("the issue files the comments it was started from, even if one is added while it is written", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true, issue: { number: 7 }, notes: [], warnings: [] } as never)
  await open()
  fireEvent.keyDown(screen.getByRole("dialog"), { key: "c" })
  const [, after] = panes()
  await addPin(after!, "First")
  fireEvent.click(screen.getByRole("button", { name: "Create issue" }))
  expect((screen.getByRole("checkbox", { name: "Include comment 1 in the issue" }) as HTMLInputElement).disabled).toBe(true)
  expect((screen.getByRole("button", { name: "Delete comment 1" }) as HTMLButtonElement).disabled).toBe(true)

  await addPin(after!, "Second")
  fireEvent.click(within(screen.getByRole("form", { name: "New issue" })).getByRole("button", { name: "Create issue" }))
  await waitFor(() => expect(post).toHaveBeenCalled())
  const body = String((post.mock.calls[0]![1] as FormData).get("body"))
  expect(body).toContain("1. First")
  expect(body).not.toContain("Second")
  await screen.findByText("Board #7")
  const second = screen.getByRole("checkbox", { name: "Include comment 2 in the issue" }) as HTMLInputElement
  expect(second.checked).toBe(true)
  expect(screen.queryByRole("checkbox", { name: "Include comment 1 in the issue" })).toBeNull()
})

test("moving to another screen drops a half-written issue instead of carrying it over", async () => {
  await open()
  fireEvent.keyDown(screen.getByRole("dialog"), { key: "c" })
  await addPin(panes()[1]!, "First")
  fireEvent.click(screen.getByRole("button", { name: "Create issue" }))
  expect(screen.getByRole("form", { name: "New issue" })).toBeTruthy()
  fireEvent.keyDown(screen.getByRole("dialog"), { key: "]" })
  expect(screen.queryByRole("form", { name: "New issue" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Show comment 1 on the after screenshot" })).toBeNull()
})

test("a pin added after another was deleted starts ticked, whatever the deleted one was", async () => {
  await open()
  fireEvent.keyDown(screen.getByRole("dialog"), { key: "c" })
  const [, after] = panes()
  await addPin(after!, "First")
  fireEvent.click(screen.getByRole("checkbox", { name: "Include comment 1 in the issue" }))
  fireEvent.click(screen.getByRole("button", { name: "Delete comment 1" }))
  await addPin(after!, "Second")
  const box = screen.getByRole("checkbox", { name: "Include comment 2 in the issue" }) as HTMLInputElement
  expect(box.checked).toBe(true)
})

test("a screenshot that could not be attached is said so, and is not claimed as attached", async () => {
  vi.mocked(annotatedShot).mockResolvedValueOnce(null)
  vi.spyOn(api, "post").mockResolvedValue({ ok: true, issue: { number: 7 }, notes: [], warnings: [] } as never)
  await open()
  fireEvent.keyDown(screen.getByRole("dialog"), { key: "c" })
  await addPin(panes()[1]!, "First")
  fireEvent.click(screen.getByRole("button", { name: "Create issue" }))
  expect(screen.queryByText(/is attached/)).toBeNull()
  fireEvent.click(within(screen.getByRole("form", { name: "New issue" })).getByRole("button", { name: "Create issue" }))
  expect(await screen.findByText("The after screenshot could not be attached. The issue links to the saved file instead.")).toBeTruthy()
  expect(screen.queryByText(/Attached:/)).toBeNull()
})
