import type { Session } from "@/api/types"
import { useApp } from "@/lib/store"

export function abortError(): DOMException {
  return new DOMException("The operation was aborted.", "AbortError")
}

export class ApiError extends Error {
  readonly status: number
  readonly fields?: Record<string, string>

  constructor(status: number, message: string, fields?: Record<string, string>) {
    super(message)
    this.name = "ApiError"
    this.status = status
    this.fields = fields
  }
}

const fallback = "Something went wrong. Try again."

/** Pages the factory versions (ETag) answer 304 while nothing changed. A browser turns that into the cached 200 by
 * itself; if one reaches us anyway, the last body of the same path stands for it. */
const remembered = new Map<string, unknown>()
const REMEMBERED_MAX = 64

async function send<T>(method: "GET" | "POST", path: string, init: RequestInit): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, { ...init, method, credentials: "same-origin", headers: { ...init.headers, Accept: "application/json" } })
    if (init.signal?.aborted) throw abortError()
  } catch (err) {
    if (err instanceof DOMException && err.name === "AbortError") throw err
    throw new ApiError(0, "The factory could not be reached. Check the connection and try again.")
  }
  const text = await res.text()
  if (init.signal?.aborted) throw abortError()
  let payload: unknown = null
  if (text) {
    try {
      payload = JSON.parse(text)
    } catch {
      payload = null
    }
  }
  if (res.status === 304 && method === "GET" && remembered.has(path)) return remembered.get(path) as T
  if (res.ok && method === "GET" && res.headers.get("ETag")) {
    remembered.delete(path)
    remembered.set(path, payload)
    if (remembered.size > REMEMBERED_MAX) remembered.delete(remembered.keys().next().value as string)
  }
  if (!res.ok) {
    const message = typeof payload === "object" && payload !== null && "error" in payload && typeof payload.error === "string" ? payload.error : fallback
    const fields: Record<string, string> = {}
    if (typeof payload === "object" && payload !== null && "fields" in payload && typeof payload.fields === "object" && payload.fields !== null) {
      for (const [k, v] of Object.entries(payload.fields)) {
        if (typeof v === "string") fields[k] = v
      }
    }
    if (res.status === 401) {
      remembered.clear()
      const { session, setSession } = useApp.getState()
      if (session?.signedIn) setSession({ signedIn: false, mail: session.mail })
    }
    throw new ApiError(res.status, message, Object.keys(fields).length > 0 ? fields : undefined)
  }
  return payload as T
}

export type Form = Record<string, string | string[]>

export const api = {
  get<T>(path: string, signal?: AbortSignal): Promise<T> {
    return send<T>("GET", path, signal ? { signal } : {})
  },
  post<T = { ok: true }>(path: string, form: Form | FormData = {}): Promise<T> {
    const { session } = useApp.getState()
    const headers: Record<string, string> = {}
    if (session?.signedIn) headers["X-CSRF-Token"] = session.csrf
    if (form instanceof FormData) {
      return send<T>("POST", path, { headers, body: form })
    }
    const params = new URLSearchParams()
    for (const [k, v] of Object.entries(form)) {
      if (Array.isArray(v)) {
        for (const item of v) {
          params.append(k, item)
        }
      } else {
        params.append(k, v)
      }
    }
    headers["Content-Type"] = "application/x-www-form-urlencoded"
    return send<T>("POST", path, { headers, body: params.toString() })
  },
  session(signal?: AbortSignal): Promise<Session> {
    return api.get<Session>("/api/session", signal)
  },
}
