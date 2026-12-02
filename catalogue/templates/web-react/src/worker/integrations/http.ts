export class HttpError extends Error {
  readonly status: number

  constructor(status: number, message: string) {
    super(message)
    this.name = "HttpError"
    this.status = status
  }
}

export type HttpOptions = {
  fetch?: typeof fetch
  timeoutMs?: number
  retries?: number
  backoffMs?: number
  sleep?: (ms: number) => Promise<void>
}

const RETRY_AFTER_CAP_MS = 5_000

function retryable(status: number): boolean {
  return status === 429 || status >= 500
}

function waitMs(res: Response | undefined, attempt: number, backoffMs: number): number {
  const seconds = Number(res?.headers.get("retry-after"))
  if (Number.isFinite(seconds) && seconds > 0) return Math.min(seconds * 1000, RETRY_AFTER_CAP_MS)
  return backoffMs * 2 ** attempt
}

export async function requestJson<T>(url: string, init: RequestInit = {}, options: HttpOptions = {}): Promise<T> {
  const call = options.fetch ?? fetch
  const timeoutMs = options.timeoutMs ?? 10_000
  const retries = options.retries ?? 2
  const backoffMs = options.backoffMs ?? 250
  const sleep = options.sleep ?? ((ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms)))
  const host = new URL(url).host

  for (let attempt = 0; ; attempt++) {
    let res: Response | undefined
    try {
      res = await call(url, { ...init, signal: AbortSignal.timeout(timeoutMs) })
    } catch {
      if (attempt >= retries) throw new HttpError(0, `${host} did not answer`)
      await sleep(waitMs(undefined, attempt, backoffMs))
      continue
    }
    if (res.ok) return (await res.json()) as T
    if (!retryable(res.status) || attempt >= retries) throw new HttpError(res.status, `${host} answered ${res.status}`)
    await sleep(waitMs(res, attempt, backoffMs))
  }
}
