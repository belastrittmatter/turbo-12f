import { expect, test } from "vite-plus/test"

import type { OpenFinding } from "@/api/types"
import { findingsFromReason, groupFindings, plainBlocker, technicalText } from "@/components/conversation/blocker"

const shot = (screen: string, viewport: string, after = "the page opens"): OpenFinding => ({
  lane: "t4",
  laneTitle: "Telemetry drawer",
  role: "qc",
  step: "qa",
  severity: "blocking",
  rule: "qc-ui-capture",
  message: `shots of ${screen} at ${viewport} after "${after}" were still not byte-identical after 5 s: the page is not deterministic`,
})

test("the same screen and step on three viewports is one row with three viewport chips", () => {
  const groups = groupFindings([shot("office", "375x812"), shot("office", "768x1024"), shot("office", "1440x900"), shot("office", "375x812")])
  expect(groups).toHaveLength(1)
  expect(groups[0]).toMatchObject({ screen: "office", after: "the page opens", rule: "qc-ui-capture", step: "qa", viewports: ["375x812", "768x1024", "1440x900"] })
  expect(groups[0]!.message).toContain("at 375x812, 768x1024, 1440x900 after")
})

test("another screen or another step is its own row", () => {
  const groups = groupFindings([shot("office", "375x812"), shot("drawer", "375x812"), shot("office", "375x812", "the drawer opens")])
  expect(groups.map((g) => [g.screen, g.after])).toEqual([
    ["office", "the page opens"],
    ["drawer", "the page opens"],
    ["office", "the drawer opens"],
  ])
})

test("a finding with a rule and a place keeps both and is not merged into a different message", () => {
  const groups = groupFindings([
    { lane: "t1", laneTitle: "A", role: "qc", step: "lint", severity: "blocking", rule: "no-unused", path: "src/a.ts", line: 7, message: "unused import" },
    { lane: "t1", laneTitle: "A", role: "qc", step: "lint", severity: "blocking", rule: "no-unused", path: "src/b.ts", line: 2, message: "unused variable" },
  ])
  expect(groups).toHaveLength(2)
  expect(groups[0]).toMatchObject({ path: "src/a.ts", line: 7, viewports: [] })
})

test("the lines of a reason become findings without the list marker or severity tag", () => {
  const found = findingsFromReason("- [blocking] first problem\n- [should-fix] second\n\n  plain third", "t1", "A")
  expect(found.map((f) => f.message)).toEqual(["first problem", "second", "plain third"])
})

test("unstable shots are explained in one sentence a non-developer can act on", () => {
  const plain = plainBlocker("Drawer", groupFindings([shot("office", "375x812"), shot("drawer", "375x812")]), "")
  expect(plain.what).toBe("The pictures of office and drawer kept changing between shots, so the checks cannot tell if it looks right.")
  expect(plain.todo).toMatch(/^Tell the factory how to make the page hold still/)
})

test("a part with only a raw reason is named, never quoted, as the headline", () => {
  const raw = "- [blocking] something very long and technical".repeat(5)
  const plain = plainBlocker("Drawer", groupFindings(findingsFromReason(raw, "t1", "Drawer")), raw)
  expect(plain.what).toBe("“Drawer” stopped and needs you.")
})

test("the copied text names the part, the reason and every row once", () => {
  const text = technicalText("Telemetry drawer", "t4", groupFindings([shot("office", "375x812"), shot("office", "768x1024")]), "qa blocked 3 times")
  expect(text.split("\n")[0]).toBe("Part: Telemetry drawer (t4)")
  expect(text).toContain("Reason: qa blocked 3 times")
  expect(text).toContain('1. screen=office viewports=375x812,768x1024 step="the page opens" check=qa rule=qc-ui-capture')
  expect(text.match(/^\d+\. /gm)).toHaveLength(1)
})
