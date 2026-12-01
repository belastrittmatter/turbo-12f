import { Hono, type ErrorHandler, type MiddlewareHandler } from "hono"
import { HTTPException } from "hono/http-exception"

import { isPageRoute } from "../shared/routes"
import { listPosts } from "./lib/posts"

type Bindings = { DB: D1Database; ASSETS: Fetcher; T12_NOW?: string }

export const handleError: ErrorHandler = (err, c) => {
  if (err instanceof HTTPException) {
    if (err.res) return err.getResponse()
    if (c.req.path.startsWith("/api/")) return c.json({ error: err.message }, err.status)
    return err.getResponse()
  }
  console.error(err)
  if (c.req.path.startsWith("/api/")) return c.json({ error: "Internal server error" }, 500)
  return c.text("Internal server error", 500)
}

const app = new Hono<{ Bindings: Bindings }>()

app.onError(handleError)

// Every API write must come from this site: a page on another site can make a browser send a POST here. Checking it
// once here covers each route mounted below, so a new route cannot forget it.
export const sameOriginWrites: MiddlewareHandler = async (c, next) => {
  const origin = c.req.header("origin")
  if (origin && !["GET", "HEAD", "OPTIONS"].includes(c.req.method) && origin !== new URL(c.req.url).origin) {
    return c.json({ error: "Forbidden" }, 403)
  }
  await next()
}

app.use("/api/*", sameOriginWrites)

app.get("/healthz", (c) => c.text("ok"))

app.get("/api/posts", async (c) => c.json(await listPosts(c.env.DB)))

app.all("/api/*", (c) => c.json({ error: "Not found" }, 404))

app.get("*", async (c) => {
  const shell = await c.env.ASSETS.fetch(new URL("/index.html", c.req.url))
  const status = isPageRoute(c.req.path) ? 200 : 404
  return new Response(shell.body, { status, headers: { "content-type": "text/html; charset=utf-8" } })
})

export default app
