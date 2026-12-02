import { expect, test } from "vite-plus/test"

import type { FeedbackItem } from "@/api/types"
import { browserLabel, feedbackContext, feedbackFields, feedbackIssueMarkdown, feedbackTitle } from "@/lib/feedback"

const chromeLinux = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/150.0.0.0 Safari/537.36"
const edgeWindows = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/150.0.0.0 Safari/537.36 Edg/150.0.0.0"
const safariIphone = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1"

test("the browser label names the browser, system and window, and Edge is not read as Chrome", () => {
  expect(browserLabel(chromeLinux, 1440, 900)).toBe("Chrome 150 · Linux · 1440×900")
  expect(browserLabel(edgeWindows, 390, 844)).toBe("Edge 150 · Windows · 390×844")
  expect(browserLabel(safariIphone, 390, 844)).toBe("Safari 18 · iOS · 390×844")
  expect(browserLabel("", 0, 0)).toBe("Unknown browser")
})

test("the context keeps the path without its query, so a sign-in token in the address never travels", () => {
  const c = feedbackContext({
    pathname: "/c/r-1/conversation",
    conversation: "r-1",
    project: "bakery-blog",
    team: "acme",
    version: "abc1234",
    now: new Date("2026-12-02T10:00:00Z"),
    ua: chromeLinux,
    width: 390,
    height: 844,
  })
  expect(c).toMatchObject({ page: "/c/r-1/conversation", conversation: "r-1", project: "bakery-blog", team: "acme", version: "abc1234", clientTime: "2026-12-02T10:00:00.000Z" })
  expect(c.browser).toBe("Chrome 150 · Linux · 390×844")
  expect(c.shownTime).not.toBe("")
})

test("the form fields trim the text and carry the retry key", () => {
  const c = feedbackContext({ pathname: "/", conversation: "", project: "", team: "", version: "", now: new Date("2026-12-02T10:00:00Z"), ua: chromeLinux, width: 1, height: 1 })
  const f = feedbackFields({ wentWrong: "  It broke \n", goal: " Ship ", suggestion: "" }, c, "key-1", "Boom")
  expect(f).toMatchObject({ key: "key-1", wentWrong: "It broke", goal: "Ship", suggestion: "", detail: "Boom", page: "/" })
})

const item: FeedbackItem = {
  id: 7,
  status: "new",
  email: "ada@example.com",
  name: "Ada",
  team: "acme",
  page: "/c/r-1/conversation",
  conversation: "r-1",
  project: "bakery-blog",
  version: "abc1234",
  browser: "Chrome 150 · Linux · 390×844",
  detail: "",
  clientTime: "",
  at: "2026-12-02T10:00:12Z",
  wentWrong: "The Send button did nothing\nI clicked it twice",
  goal: "Answer a question",
  suggestion: "",
  pictures: [{ name: "shot.png", mimeType: "image/png", bytes: 10, url: "/api/feedback/7/images/0" }],
}

test("Copy as issue puts the title first, then the words, the context and the picture links", () => {
  const md = feedbackIssueMarkdown(item, "https://app.example.com")
  expect(md.startsWith("# The Send button did nothing I clicked it twice\n")).toBe(true)
  expect(md).toContain("## What went wrong\nThe Send button did nothing\nI clicked it twice")
  expect(md).toContain("## What they were trying to do\nAnswer a question")
  expect(md).toContain("- Reported by: Ada (ada@example.com)")
  expect(md).toContain("- Page: https://app.example.com/c/r-1/conversation")
  expect(md).toContain("- Conversation: `r-1`")
  expect(md).toContain("- Sent: 2026-12-02 10:00 UTC")
  expect(md).toContain("- [shot.png](https://app.example.com/api/feedback/7/images/0)")
  expect(md).not.toContain("How they would fix it")
})

test("Copy as issue leaves out what the report did not say", () => {
  const md = feedbackIssueMarkdown({ ...item, name: "", team: "", page: "", conversation: "", project: "", pictures: [], suggestion: "Show a spinner" }, "https://app.example.com")
  expect(md).toContain("## How they would fix it\nShow a spinner")
  expect(md).toContain("- Reported by: ada@example.com")
  expect(md).not.toContain("- Page:")
  expect(md).not.toContain("- Team:")
  expect(md).not.toContain("## Pictures")
})

test("a long first line becomes a short title", () => {
  expect(feedbackTitle({ wentWrong: `${"word ".repeat(40)}end` }).length).toBeLessThanOrEqual(80)
})
