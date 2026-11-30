import { expect, test } from "vite-plus/test"

import type { Pair } from "./pairs"
import { issueBody, issueTitle, type Pin } from "./pins"

const pair: Pair = {
  what: 'post-page at 375x812 after "opens the post" (BLOG-SC-002) looks different from staging, and the plan did not predict it',
  before: "0001-before.png",
  after: "0002-after.png",
  predicted: false,
  screen: "post-page",
  width: 375,
  height: 812,
}
const pin = (n: number, side: Pin["side"], note: string): Pin => ({ id: `p${n}`, n, side, x: 1234.4, y: 56, note })
const links = { before: "https://x/b.png", after: "https://x/a.png" }

test("an issue about one comment is titled by the screen and the note's first line", () => {
  expect(issueTitle(pair, [pin(1, "after", "Header is cut off\nsecond line")])).toBe("post-page at 375 × 812: Header is cut off")
  expect(issueTitle(pair, [pin(1, "after", "a"), pin(2, "before", "b")])).toBe("post-page at 375 × 812: 2 visual comments")
})

test("the issue body carries the screen, viewport, notes, their places and links only to the sides that have comments", () => {
  const body = issueBody(pair, [pin(1, "after", "Header is cut off"), pin(2, "after", "Nav missing")], links)
  expect(body).toContain("**Screen:** post-page")
  expect(body).toContain("**Viewport:** 375 × 812")
  expect(body).toContain("**What the check said:** post-page at 375x812 after")
  expect(body).toContain("1. Header is cut off")
  expect(body).toContain("On the after screenshot, 1,234 px across and 56 px down.")
  expect(body).toContain("Saved after screenshot: https://x/a.png")
  expect(body).not.toContain("Saved before screenshot")
})

test("a screen the plan named has no finding line", () => {
  expect(issueBody({ ...pair, predicted: true, what: "post-page at 375x812" }, [pin(1, "before", "x")], links)).not.toContain("What the check said")
})
