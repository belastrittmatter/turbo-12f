import { Hono } from "hono"
import { HTTPException } from "hono/http-exception"
import { describe, expect, it, vi } from "vitest"

import app, { handleError } from "../../src/worker/index"

function fakeDb(): D1Database {
  return {
    prepare: () => ({
      all: async () => ({ results: [] }),
    }),
  } as unknown as D1Database
}

function fakeAssets(): Fetcher {
  return {
    fetch: async () => new Response("<!doctype html><div id=\"root\"></div>"),
  } as unknown as Fetcher
}

describe("worker", () => {
  it("answers the health check", async () => {
    const res = await app.request("/healthz", {}, { DB: fakeDb(), ASSETS: fakeAssets() })
    expect(res.status).toBe(200)
    expect(await res.text()).toBe("ok")
  })

  it("returns 404 JSON for unknown api routes", async () => {
    const res = await app.request("/api/missing", {}, { DB: fakeDb(), ASSETS: fakeAssets() })
    expect(res.status).toBe(404)
    expect(await res.json()).toEqual({ error: "Not found" })
  })

  it("refuses an API write from another site and lets the site's own through", async () => {
    const env = { DB: fakeDb(), ASSETS: fakeAssets() }
    const write = (origin: string) => app.request("http://127.0.0.1:8787/api/missing", { method: "POST", headers: { Origin: origin } }, env)
    expect((await write("https://other-site.example")).status).toBe(403)
    expect((await write("http://127.0.0.1:8787")).status).toBe(404)
  })

  it("serves the SPA shell with 200 on known page routes and 404 on unknown routes", async () => {
    const home = await app.request("/", {}, { DB: fakeDb(), ASSETS: fakeAssets() })
    expect(home.status).toBe(200)
    expect(home.headers.get("content-type")).toBe("text/html; charset=utf-8")
    expect(await home.text()).toContain("<!doctype html>")

    const missing = await app.request("/nope", {}, { DB: fakeDb(), ASSETS: fakeAssets() })
    expect(missing.status).toBe(404)
    expect(missing.headers.get("content-type")).toBe("text/html; charset=utf-8")
    expect(await missing.text()).toContain("<!doctype html>")
  })
})

describe("handleError", () => {
  it("formats HTTPException without custom response as API JSON", async () => {
    const testApp = new Hono().onError(handleError).get("/api/fail", () => {
      throw new HTTPException(403, { message: "Forbidden" })
    })
    const res = await testApp.request("/api/fail")
    expect(res.status).toBe(403)
    expect(await res.json()).toEqual({ error: "Forbidden" })
  })

  it("preserves HTTPException custom responses and headers", async () => {
    const testApp = new Hono().onError(handleError).get("/api/auth", () => {
      throw new HTTPException(401, {
        res: new Response("Unauthorized", {
          status: 401,
          headers: { "WWW-Authenticate": 'Bearer realm="api"' },
        }),
      })
    })
    const res = await testApp.request("/api/auth")
    expect(res.status).toBe(401)
    expect(res.headers.get("WWW-Authenticate")).toBe('Bearer realm="api"')
    expect(await res.text()).toBe("Unauthorized")
  })

  it("logs unexpected errors and returns generic JSON on API routes", async () => {
    const errorSpy = vi.spyOn(console, "error").mockImplementation(() => {})
    try {
      const testApp = new Hono().onError(handleError).get("/api/boom", () => {
        throw new Error("SQLITE_BUSY: secret detail")
      })
      const res = await testApp.request("/api/boom")
      const body = await res.text()
      expect(res.status).toBe(500)
      expect(JSON.parse(body)).toEqual({ error: "Internal server error" })
      expect(body).not.toContain("SQLITE_BUSY")
      expect(body).not.toContain("secret detail")
      expect(errorSpy).toHaveBeenCalledTimes(1)
    } finally {
      errorSpy.mockRestore()
    }
  })

  it("logs unexpected errors and returns plain text on non-API routes", async () => {
    const errorSpy = vi.spyOn(console, "error").mockImplementation(() => {})
    try {
      const testApp = new Hono().onError(handleError).get("/page", () => {
        throw new Error("boom")
      })
      const res = await testApp.request("/page")
      expect(res.status).toBe(500)
      expect(res.headers.get("content-type")).toContain("text/plain")
      expect(await res.text()).toBe("Internal server error")
      expect(errorSpy).toHaveBeenCalledTimes(1)
    } finally {
      errorSpy.mockRestore()
    }
  })
})
