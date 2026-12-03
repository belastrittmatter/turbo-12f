import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { PictureEditor } from "@/components/account/avatar-editor"
import { Avatar, PersonAvatar } from "@/components/avatar"
import { AVATAR_PRESETS, parsePicture } from "@/lib/avatar"
import { resetPeople } from "@/lib/people"

beforeEach(() => resetPeople())
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

test("a descriptor is initials, a generated preset or an uploaded image, and anything else falls back to initials", () => {
  expect(parsePicture("")).toEqual({ kind: "initials" })
  expect(parsePicture("preset:apex")).toEqual({ kind: "preset", name: "apex" })
  expect(parsePicture("preset:unknown")).toEqual({ kind: "initials" })
  const sha = "a".repeat(64)
  expect(parsePicture(`blob:${sha}`)).toEqual({ kind: "image", url: `/api/avatar/${sha}` })
  expect(parsePicture("blob:../../etc/passwd")).toEqual({ kind: "initials" })
  expect(parsePicture("https://evil.test/a.png")).toEqual({ kind: "initials" })
})

test("the avatar draws initials, a preset or the uploaded image", () => {
  const { container, rerender } = render(<Avatar label="Ada Lovelace" />)
  expect(container.textContent).toBe("AL")
  rerender(<Avatar label="Ada" descriptor="preset:podium" />)
  expect(screen.getByRole("img", { name: "Podium", hidden: true })).toBeTruthy()
  rerender(<Avatar label="Ada" descriptor={`blob:${"b".repeat(64)}`} />)
  expect(container.querySelector("img")?.getAttribute("src")).toBe(`/api/avatar/${"b".repeat(64)}`)
})

test("a person's picture comes from the directory of people they share a team with", async () => {
  vi.spyOn(api, "get").mockResolvedValue({ people: [{ email: "kim@example.com", handle: "kim", avatar: "preset:lap" }] })
  render(<PersonAvatar email="Kim@Example.com" label="Kim" />)
  expect(await screen.findByRole("img", { name: "Lap", hidden: true })).toBeTruthy()
})

test("choosing a generated picture posts only its name; removing it posts clear", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({ notice: "Picture saved." })
  vi.spyOn(api, "get").mockResolvedValue({ people: [] })
  const onSaved = vi.fn()
  render(<PictureEditor path="/api/account/avatar" current="preset:apex" label="Ada" noun="avatar" onSaved={onSaved} />)

  fireEvent.click(screen.getByRole("button", { name: "Change avatar" }))
  expect(AVATAR_PRESETS.length).toBe(12)
  expect(await screen.findByRole("button", { name: "Apex" })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Apex" }).getAttribute("aria-pressed")).toBe("true")
  fireEvent.click(screen.getByRole("button", { name: "Podium" }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/account/avatar", { preset: "podium" }))
  expect(onSaved).toHaveBeenCalled()
})

test("a picture over 4 MB is refused before it is sent", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({})
  render(<PictureEditor path="/api/t/bakery/icon" current="" label="Bakery" square noun="icon" onSaved={() => {}} />)
  fireEvent.click(screen.getByRole("button", { name: "Change icon" }))
  const input = (await screen.findByLabelText("Upload an icon")) as HTMLInputElement
  const big = new File([new Uint8Array(4 * 1024 * 1024 + 1)], "big.png", { type: "image/png" })
  fireEvent.change(input, { target: { files: [big] } })
  expect(await screen.findByRole("alert")).toBeTruthy()
  expect(post).not.toHaveBeenCalled()
})

test("custom avatar upload shows aria-busy Uploading… state until saved and clears file input for retry after errors", async () => {
  let resolveUpload!: (v: { notice: string }) => void
  const post = vi
    .spyOn(api, "post")
    .mockRejectedValueOnce(new Error("Upload failed"))
    .mockImplementationOnce(() => new Promise<{ notice: string }>((r) => { resolveUpload = r }))
  vi.spyOn(api, "get").mockResolvedValue({ people: [] })
  const onSaved = vi.fn()

  render(<PictureEditor path="/api/account/avatar" current="" label="Ada" noun="avatar" onSaved={onSaved} />)
  fireEvent.click(screen.getByRole("button", { name: "Change avatar" }))
  const input = (await screen.findByLabelText("Upload an avatar")) as HTMLInputElement
  const valueSetter = vi.spyOn(input, "value", "set")
  const pic = new File([new Uint8Array([137, 80, 78, 71])], "me.png", { type: "image/png" })

  // First attempt fails: input value setter must be reset to "" so retrying the same file fires cleanly.
  fireEvent.change(input, { target: { files: [pic] } })
  expect(valueSetter).toHaveBeenCalledWith("")
  expect(await screen.findByRole("alert")).toBeTruthy()
  expect(screen.getByRole("button", { name: "Upload a picture" }).getAttribute("aria-busy")).toBe("false")

  // Second attempt stays in flight: upload button shows aria-busy="true", "Uploading…", and blocks concurrent file picks.
  fireEvent.change(input, { target: { files: [pic] } })
  const uploadingBtn = await screen.findByRole("button", { name: "Uploading…" })
  expect(uploadingBtn.getAttribute("aria-busy")).toBe("true")
  expect((uploadingBtn as HTMLButtonElement).disabled).toBe(true)
  expect(input.disabled).toBe(true)
  fireEvent.change(input, { target: { files: [pic] } })
  expect(post).toHaveBeenCalledTimes(2)

  resolveUpload({ notice: "Picture saved." })
  await vi.waitFor(() => expect(onSaved).toHaveBeenCalledTimes(1))
  expect(post).toHaveBeenCalledTimes(2)
})
