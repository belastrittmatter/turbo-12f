import { useApp } from "@/lib/store"

type CacheEntry<T = unknown> = {
  data: T
  at: number
}

const memory = new Map<string, CacheEntry>()
const STORAGE_PREFIX = "t12:swr:"
const DEFAULT_MAX_AGE_MS = 10 * 60_000

function userKey(): string {
  try {
    const s = useApp.getState().session
    if (s?.signedIn && s.email) return s.email.toLowerCase()
  } catch {
    return "anon"
  }
  return "anon"
}

function fullKey(key: string): string {
  return `${userKey()}:${key}`
}

export function readCache<T>(key: string, maxAgeMs = DEFAULT_MAX_AGE_MS): T | null {
  const fk = fullKey(key)
  const now = Date.now()
  const mem = memory.get(fk)
  if (mem) {
    if (now - mem.at <= maxAgeMs) return mem.data as T
    memory.delete(fk)
  }
  try {
    if (typeof window === "undefined" || !window.sessionStorage) return null
    const raw = window.sessionStorage.getItem(STORAGE_PREFIX + fk)
    if (!raw) return null
    const parsed = JSON.parse(raw) as CacheEntry<T>
    if (!parsed || typeof parsed.at !== "number" || now - parsed.at > maxAgeMs) {
      window.sessionStorage.removeItem(STORAGE_PREFIX + fk)
      return null
    }
    memory.set(fk, parsed)
    return parsed.data
  } catch {
    return null
  }
}

export function writeCache<T>(key: string, data: T): void {
  const fk = fullKey(key)
  const entry: CacheEntry<T> = { data, at: Date.now() }
  memory.set(fk, entry)
  try {
    if (typeof window === "undefined" || !window.sessionStorage) return
    window.sessionStorage.setItem(STORAGE_PREFIX + fk, JSON.stringify(entry))
  } catch {
    return
  }
}

export function invalidateCache(prefix?: string): void {
  const userPrefix = `${userKey()}:`
  const match = prefix ? `${userPrefix}${prefix}` : userPrefix
  for (const k of [...memory.keys()]) {
    if (k.startsWith(match)) memory.delete(k)
  }
  try {
    if (typeof window === "undefined" || !window.sessionStorage) return
    const storagePrefix = STORAGE_PREFIX + match
    for (let i = window.sessionStorage.length - 1; i >= 0; i--) {
      const k = window.sessionStorage.key(i)
      if (k && k.startsWith(storagePrefix)) {
        window.sessionStorage.removeItem(k)
      }
    }
  } catch {
    return
  }
}

export function clearCache(): void {
  memory.clear()
  try {
    if (typeof window === "undefined" || !window.sessionStorage) return
    for (let i = window.sessionStorage.length - 1; i >= 0; i--) {
      const k = window.sessionStorage.key(i)
      if (k && k.startsWith(STORAGE_PREFIX)) {
        window.sessionStorage.removeItem(k)
      }
    }
  } catch {
    return
  }
}
