const grouped = new Intl.NumberFormat("en-US")
const money = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" })
const percent = new Intl.NumberFormat("en-US", { style: "percent", maximumFractionDigits: 0 })

export const formatNumber = (n: number) => grouped.format(n)
export const formatUsd = (n: number) => money.format(n)
export const formatPercent = (ratio: number) => percent.format(ratio)

export function formatDuration(seconds: number): string {
  const s = Math.round(seconds)
  if (s < 60) return `${s} s`
  const minutes = Math.round(s / 60)
  if (minutes < 60) return `${minutes} min`
  const h = Math.floor(minutes / 60)
  const m = minutes % 60
  return m === 0 ? `${h} h` : `${h} h ${m} min`
}

export function formatTime(ts: number): string {
  return new Date(ts * 1000).toLocaleString("en-GB", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" })
}

export function formatAgo(ts: number, now = Date.now() / 1000): string {
  const d = Math.max(0, now - ts)
  if (d < 60) return "just now"
  if (d < 3600) return `${Math.floor(d / 60)} min ago`
  if (d < 86400) return `${Math.floor(d / 3600)} h ago`
  if (d < 86400 * 30) return `${Math.floor(d / 86400)} d ago`
  return new Date(ts * 1000).toLocaleDateString("en-GB", { day: "numeric", month: "short", year: "numeric" })
}

export function formatAgoAt(iso: string): string {
  const ms = Date.parse(iso)
  return Number.isNaN(ms) ? "" : formatAgo(ms / 1000)
}

export function formatDay(date: string): string {
  return new Date(`${date}T00:00:00`).toLocaleDateString("en-GB", { day: "numeric", month: "short" })
}

export function matches(query: string, ...fields: string[]): boolean {
  const q = query.trim().toLowerCase()
  return q === "" || fields.some((f) => f.toLowerCase().includes(q))
}

const clock = new Intl.DateTimeFormat("en-GB", { hour: "2-digit", minute: "2-digit" })
const fullStamp = new Intl.DateTimeFormat("en-GB", { dateStyle: "long", timeStyle: "medium" })

const startOfDay = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()

/** "10:42" today, "Yesterday 10:42", "28 Nov, 10:42" this year, "28 Nov 2025, 10:42" before. */
export function formatStamp(ts: number, now = Date.now()): string {
  const at = new Date(ts * 1000)
  const time = clock.format(at)
  const days = Math.round((startOfDay(new Date(now)) - startOfDay(at)) / 86_400_000)
  if (days === 0) return time
  if (days === 1) return `Yesterday ${time}`
  const sameYear = at.getFullYear() === new Date(now).getFullYear()
  const day = at.toLocaleDateString("en-GB", { day: "numeric", month: "short", ...(sameYear ? {} : { year: "numeric" }) })
  return `${day}, ${time}`
}

/** The full date and time with seconds, for a tooltip. */
export const formatStampFull = (ts: number): string => fullStamp.format(new Date(ts * 1000))

/** "45s", "1m 12s", "2m", "1h 5m": how long something took, to the second until an hour. */
export function formatTook(seconds: number): string {
  const s = Math.round(seconds)
  if (s < 60) return `${s}s`
  const m = Math.floor(s / 60)
  if (m < 60) return s % 60 === 0 ? `${m}m` : `${m}m ${s % 60}s`
  const h = Math.floor(m / 60)
  return m % 60 === 0 ? `${h}h` : `${h}h ${m % 60}m`
}
