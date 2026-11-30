import { expect, test } from "vite-plus/test"

import { formatStamp, formatStampFull, formatTook } from "@/lib/format"

const at = (y: number, mo: number, d: number, h: number, mi: number) => new Date(y, mo - 1, d, h, mi, 7).getTime() / 1000
const now = new Date(2026, 10, 30, 15, 0, 0).getTime()

test("a reply from today shows only the time", () => {
  expect(formatStamp(at(2026, 11, 30, 10, 42), now)).toBe("10:42")
})

test("a reply from yesterday says so, even just past midnight", () => {
  expect(formatStamp(at(2026, 11, 29, 23, 59), now)).toBe("Yesterday 23:59")
  expect(formatStamp(at(2026, 11, 29, 0, 5), now)).toBe("Yesterday 00:05")
})

test("older replies show the date, with the year only when it is not this year", () => {
  expect(formatStamp(at(2026, 11, 28, 9, 5), now)).toBe("28 Nov, 09:05")
  expect(formatStamp(at(2025, 12, 31, 18, 30), now)).toBe("31 Dec 2025, 18:30")
})

test("the tooltip carries the full date and time with seconds", () => {
  expect(formatStampFull(at(2026, 11, 30, 10, 42))).toContain("30 November 2026")
  expect(formatStampFull(at(2026, 11, 30, 10, 42))).toContain("10:42:07")
})

test("how long it took reads in seconds, minutes and hours", () => {
  expect(formatTook(45)).toBe("45s")
  expect(formatTook(72)).toBe("1m 12s")
  expect(formatTook(120)).toBe("2m")
  expect(formatTook(3900)).toBe("1h 5m")
  expect(formatTook(7200)).toBe("2h")
})
