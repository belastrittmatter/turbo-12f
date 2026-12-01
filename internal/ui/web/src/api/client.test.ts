import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import { resetAppStore, useApp } from "@/lib/store"
import { deferred, headerOf } from "@/lib/test-utils"

const fetchMock = vi.fn<typeof fetch>()

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock)
  resetAppStore({ signedIn: true, mail: true, email: "a@b.c", operator: false, hasPassword: false, csrf: "tok" })
})

afterEach(() => {
  fetchMock.mockReset()
  resetAppStore()
  vi.unstubAllGlobals()
})

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status })

test("post sends the csrf header and a form-encoded body", async () => {
  fetchMock.mockResolvedValue(json(200, { ok: true }))
  await api.post("/api/r/x/answer", { text: "hello world", decide: "1" })
  const [path, init] = fetchMock.mock.calls[0] ?? []
  expect(path).toBe("/api/r/x/answer")
  expect(init?.method).toBe("POST")
  expect(headerOf(init, "X-CSRF-Token")).toBe("tok")
  expect(headerOf(init, "Content-Type")).toBe("application/x-www-form-urlencoded")
  expect(init?.body).toBe("text=hello+world&decide=1")
})

test("post sends FormData with csrf header and lets browser set multipart boundary", async () => {
  fetchMock.mockResolvedValue(json(200, { ok: true }))
  const fd = new FormData()
  fd.set("text", "")
  fd.append("images", new File([new Uint8Array([1, 2, 3])], "shot.png", { type: "image/png" }))
  await api.post("/api/requests", fd)
  const [path, init] = fetchMock.mock.calls[0] ?? []
  expect(path).toBe("/api/requests")
  expect(headerOf(init, "X-CSRF-Token")).toBe("tok")
  expect(headerOf(init, "Content-Type")).toBeUndefined()
  expect(init?.body).toBe(fd)
})

test("a non-2xx answer becomes an ApiError with the server sentence", async () => {
  fetchMock.mockResolvedValue(json(409, { error: "A job is running." }))
  const err = await api.post("/api/r/x/build").catch((e: unknown) => e)
  expect(err).toBeInstanceOf(ApiError)
  expect(err).toMatchObject({ status: 409, message: "A job is running." })
})

test("401 signs the session out", async () => {
  fetchMock.mockResolvedValue(json(401, { error: "sign in" }))
  await expect(api.get("/api/home")).rejects.toMatchObject({ status: 401 })
  expect(useApp.getState().session).toEqual({ signedIn: false, mail: true })
})

test("a failed fetch is reported as an unreachable factory", async () => {
  fetchMock.mockRejectedValue(new TypeError("network"))
  await expect(api.get("/api/home")).rejects.toMatchObject({ status: 0 })
})

test("aborted 401 responses in get do not sign out the active session", async () => {
  const ctl = new AbortController()
  const body = deferred<string>()
  fetchMock.mockResolvedValueOnce({
    ok: false,
    status: 401,
    headers: new Headers(),
    text: () => body.promise,
  } as Response)
  const req = api.get("/api/home", ctl.signal)
  await Promise.resolve()
  ctl.abort()
  body.resolve(JSON.stringify({ error: "sign in" }))
  await expect(req).rejects.toMatchObject({ name: "AbortError" })
  expect(useApp.getState().session?.signedIn).toBe(true)
})

test("a 304 stands for the last body of the same path", async () => {
  fetchMock.mockResolvedValueOnce(new Response(JSON.stringify({ n: 1 }), { status: 200, headers: { ETag: '"v1"' } }))
  fetchMock.mockResolvedValueOnce(new Response(null, { status: 304, headers: { ETag: '"v1"' } }))
  expect(await api.get("/api/r/x/overview")).toEqual({ n: 1 })
  expect(await api.get("/api/r/x/overview")).toEqual({ n: 1 })
})

test("a 304 for a path never seen is an error", async () => {
  fetchMock.mockResolvedValueOnce(new Response(null, { status: 304 }))
  await expect(api.get("/api/r/never/overview")).rejects.toMatchObject({ status: 304 })
})
