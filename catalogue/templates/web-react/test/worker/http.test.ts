import { describe, expect, it, vi } from "vitest"

import { HttpError, requestJson } from "../../src/worker/integrations/http"

const json = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(body), { status, headers })

describe("requestJson", () => {
  it("retries a 503 once and returns the next answer", async () => {
    const fetchMock = vi.fn().mockResolvedValueOnce(json({}, 503)).mockResolvedValueOnce(json({ ok: true }))
    const sleep = vi.fn().mockResolvedValue(undefined)
    await expect(requestJson("https://api.example.test/v1/things", {}, { fetch: fetchMock, sleep })).resolves.toEqual({ ok: true })
    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(sleep).toHaveBeenCalledWith(250)
  })

  it("waits as long as Retry-After says, up to five seconds", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(json({}, 429, { "retry-after": "60" }))
      .mockResolvedValueOnce(json({ ok: true }))
    const sleep = vi.fn().mockResolvedValue(undefined)
    await requestJson("https://api.example.test/v1/things", {}, { fetch: fetchMock, sleep })
    expect(sleep).toHaveBeenCalledWith(5000)
  })

  it("does not retry a 401 and does not leak the request headers", async () => {
    const fetchMock = vi.fn().mockResolvedValue(json({}, 401))
    const err = await requestJson("https://api.example.test/v1/things", { headers: { authorization: "Bearer sentinel-secret" } }, { fetch: fetchMock }).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(HttpError)
    expect((err as HttpError).status).toBe(401)
    expect((err as HttpError).message).not.toContain("sentinel-secret")
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it("gives up after two retries when the network keeps failing", async () => {
    const fetchMock = vi.fn().mockRejectedValue(new TypeError("fetch failed"))
    const err = await requestJson("https://api.example.test/v1/things", {}, { fetch: fetchMock, sleep: async () => {} }).catch((e: unknown) => e)
    expect((err as HttpError).status).toBe(0)
    expect(fetchMock).toHaveBeenCalledTimes(3)
  })
})
