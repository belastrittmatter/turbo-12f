import { describe, expect, it } from "vitest"

import app from "../../src/worker/index"

function fakeAssets(): Fetcher {
  return {
    fetch: async () => new Response("<!doctype html><div id=\"root\"></div>"),
  } as unknown as Fetcher
}

describe("worker", () => {
  it("answers the health check", async () => {
    const res = await app.request("/healthz", {}, { ASSETS: fakeAssets() })
    expect(res.status).toBe(200)
    expect(await res.text()).toBe("ok")
  })

  it("returns 404 JSON for unknown api routes", async () => {
    const res = await app.request("/api/missing", {}, { ASSETS: fakeAssets() })
    expect(res.status).toBe(404)
    expect(await res.json()).toEqual({ error: "Not found" })
  })

  it("refuses an API write from another site and lets the site's own through", async () => {
    const env = { ASSETS: fakeAssets() }
    const write = (origin: string) => app.request("http://127.0.0.1:8787/api/missing", { method: "POST", headers: { Origin: origin } }, env)
    expect((await write("https://other-site.example")).status).toBe(403)
    expect((await write("http://127.0.0.1:8787")).status).toBe(404)
  })

  it("serves the SPA shell with 200 on known page routes and 404 on unknown routes", async () => {
    const home = await app.request("/", {}, { ASSETS: fakeAssets() })
    expect(home.status).toBe(200)
    expect(home.headers.get("content-type")).toBe("text/html; charset=utf-8")
    expect(await home.text()).toContain("<!doctype html>")

    const missing = await app.request("/nope", {}, { ASSETS: fakeAssets() })
    expect(missing.status).toBe(404)
    expect(await missing.text()).toContain("<!doctype html>")
  })
})
