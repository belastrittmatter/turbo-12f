import type { ActivityDay, ActivityKind, ActivityPage } from "@/api/types"

/** One day of the grid. */
export type HeatCell = { date: string; count: number; level: 0 | 1 | 2 | 3 | 4; kinds: ActivityDay["kinds"] }

const DAY = 86_400_000
const parse = (date: string) => Date.parse(`${date}T00:00:00Z`)
const format = (ms: number) => new Date(ms).toISOString().slice(0, 10)

export const addDays = (date: string, n: number) => format(parse(date) + n * DAY)

/** 0 for Sunday, like the server's weeks. */
export const weekdayOf = (date: string) => new Date(parse(date)).getUTCDay()

/**
 * The grid as weeks (columns) of seven days (rows, Sunday first). A day outside `start`..`end` is null: the first
 * week of a calendar year starts mid-week and the last week of the default view ends today.
 */
export function buildWeeks(page: Pick<ActivityPage, "start" | "end" | "days">): (HeatCell | null)[][] {
  const byDate = new Map(page.days.map((d) => [d.date, d]))
  const first = addDays(page.start, -weekdayOf(page.start))
  const weeks: (HeatCell | null)[][] = []
  for (let monday = first; monday <= page.end; monday = addDays(monday, 7)) {
    const week: (HeatCell | null)[] = []
    for (let i = 0; i < 7; i++) {
      const date = addDays(monday, i)
      if (date < page.start || date > page.end) {
        week.push(null)
        continue
      }
      const d = byDate.get(date)
      week.push({ date, count: d?.count ?? 0, level: d?.level ?? 0, kinds: d?.kinds ?? {} })
    }
    weeks.push(week)
  }
  return weeks
}

const monthNames = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"]

/** The month to name above each week, or "" where the month is the one already named. A label that would crowd the next one is dropped. */
export function monthLabels(weeks: (HeatCell | null)[][]): string[] {
  const labels = weeks.map(() => "")
  let prev = -1
  let last = -10
  weeks.forEach((week, i) => {
    const day = week.find((c) => c !== null)
    if (!day) return
    const month = Number(day.date.slice(5, 7)) - 1
    if (month === prev) return
    prev = month
    if (i - last < 3 && last >= 0) labels[last] = ""
    labels[i] = monthNames[month] ?? ""
    last = i
  })
  // A first label with only one or two weeks of its month before the next one says nothing useful.
  const firstLabel = labels.findIndex((l) => l !== "")
  const next = labels.findIndex((l, i) => i > firstLabel && l !== "")
  if (firstLabel >= 0 && next >= 0 && next - firstLabel < 3) labels[firstLabel] = ""
  return labels
}

/** Where a key moves from a day: left and right are a week, up and down a day, Home and End the ends of the weekday's row. `null` when there is no such day. */
export function neighbour(date: string, key: string, page: Pick<ActivityPage, "start" | "end">): string | null {
  const inside = (d: string) => d >= page.start && d <= page.end
  if (key === "Home" || key === "End") {
    const step = key === "Home" ? -7 : 7
    let edge = date
    while (inside(addDays(edge, step))) edge = addDays(edge, step)
    return edge === date ? null : edge
  }
  const step = { ArrowLeft: -7, ArrowRight: 7, ArrowUp: -1, ArrowDown: 1 }[key]
  const next = step === undefined ? null : addDays(date, step)
  return next !== null && inside(next) ? next : null
}

const longDate = new Intl.DateTimeFormat("en", { weekday: "long", day: "numeric", month: "long", year: "numeric", timeZone: "UTC" })
const shortDate = new Intl.DateTimeFormat("en", { weekday: "short", day: "numeric", month: "short", year: "numeric", timeZone: "UTC" })
const monthYear = new Intl.DateTimeFormat("en", { month: "long", year: "numeric", timeZone: "UTC" })

export const formatLong = (date: string) => longDate.format(parse(date))
export const formatShort = (date: string) => shortDate.format(parse(date))
export const formatMonth = (date: string) => monthYear.format(parse(date))

export const actionsLabel = (n: number) => (n === 0 ? "No activity" : n === 1 ? "1 action" : `${n} actions`)

export const kindOrder: ActivityKind[] = ["conversation", "answer", "plan", "signoff", "release", "ticket", "comment"]

/** What a kind is called in a count: "3 answers". */
export const kindNouns: Record<ActivityKind, [string, string]> = {
  conversation: ["conversation started", "conversations started"],
  answer: ["answer", "answers"],
  plan: ["plan confirmed", "plans confirmed"],
  signoff: ["sign-off", "sign-offs"],
  release: ["release", "releases"],
  ticket: ["ticket filed", "tickets filed"],
  comment: ["comment", "comments"],
}

export const kindCount = (kind: ActivityKind, n: number) => `${n} ${kindNouns[kind][n === 1 ? 0 : 1]}`
