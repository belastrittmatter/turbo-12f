import { describe, expect, test } from "vitest"
import { readAttachment, withAttachment } from "./attach"

describe("attaching a Markdown file", () => {
  test("reads the file's text without a byte-order mark or Windows line ends", async () => {
    const file = new File(["\uFEFF# SproutDo\r\n\r\n* US-1.1\r\n"], "spec.md", { type: "text/markdown" })
    expect(await readAttachment(file)).toBe("# SproutDo\n\n* US-1.1")
  })

  test("refuses a file that is not Markdown or text, an empty one and one over 120 KB", async () => {
    await expect(readAttachment(new File(["x"], "spec.pdf"))).rejects.toThrow("not a Markdown")
    await expect(readAttachment(new File(["  \n"], "empty.md"))).rejects.toThrow("is empty")
    await expect(readAttachment(new File(["x".repeat(120_001)], "big.md"))).rejects.toThrow("120 KB")
  })

  test("adds the file after what the person already typed", () => {
    expect(withAttachment("", "# Spec")).toBe("# Spec")
    expect(withAttachment("Build this:  \n", "# Spec")).toBe("Build this:\n\n# Spec")
  })
})
