import { expect, test } from "vite-plus/test"

import {
  buildTurnFormData,
  IMAGE_MAX_BYTES,
  IMAGE_MAX_PER_TURN,
  pastedImages,
  validateImageBatch,
} from "@/lib/image-attach"

const makeFile = (name: string, type: string, size = 16) => {
  const bytes = new Uint8Array(size)
  return new File([bytes], name, { type })
}

test("accepts PNG, JPEG, WebP, and GIF within limits and preserves order", () => {
  const files = [
    makeFile("a.png", "image/png"),
    makeFile("b.jpg", "image/jpeg"),
    makeFile("c.webp", "image/webp"),
    makeFile("d.gif", "image/gif"),
  ]
  const res = validateImageBatch(0, files)
  expect(res.errors).toEqual([])
  expect(res.accepted.map((f) => f.name)).toEqual(["a.png", "b.jpg", "c.webp", "d.gif"])
})

test("rejects SVG, non-images, empty files, oversized files, and excess count", () => {
  const res = validateImageBatch(3, [
    makeFile("icon.svg", "image/svg+xml"),
    makeFile("app.exe", "application/octet-stream"),
    makeFile("empty.png", "image/png", 0),
    makeFile("huge.png", "image/png", IMAGE_MAX_BYTES + 1),
    makeFile("ok1.png", "image/png"),
    makeFile("ok2.png", "image/png"),
    makeFile("ok3.png", "image/png"),
  ])
  expect(res.accepted.map((f) => f.name)).toEqual(["ok1.png", "ok2.png"])
  expect(res.errors.length).toBeGreaterThanOrEqual(5)
  expect(IMAGE_MAX_PER_TURN).toBe(5)
})

test("buildTurnFormData preserves plain form when zero images and uses FormData when images present", () => {
  expect(buildTurnFormData({ text: "hello" }, [])).toEqual({ text: "hello" })
  const fd = buildTurnFormData({ text: "", project: "shop" }, [{ file: makeFile("shot.png", "image/png") }])
  expect(fd).toBeInstanceOf(FormData)
  if (fd instanceof FormData) {
    expect(fd.get("text")).toBe("")
    expect(fd.get("project")).toBe("shop")
    expect(fd.getAll("images")).toHaveLength(1)
  }
})

test("pastedImages extracts image files from clipboard DataTransfer items", () => {
  const png = makeFile("clip.png", "image/png")
  const txt = makeFile("note.txt", "text/plain")
  const dt = {
    items: [
      { kind: "file", type: "text/plain", getAsFile: () => txt },
      { kind: "file", type: "image/png", getAsFile: () => png },
    ],
    files: [txt, png],
  } as unknown as DataTransfer
  expect(pastedImages(dt)).toEqual([png])
})
