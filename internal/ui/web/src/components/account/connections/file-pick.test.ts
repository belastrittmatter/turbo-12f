import { describe, expect, it } from "vitest"

import { detectOS, pathFor } from "@/components/account/connections/file-pick"

describe("where a sign-in file is", () => {
  it("is typed with ~ on Linux and macOS and with %USERPROFILE% and backslashes on Windows", () => {
    const path = "~/.gemini/antigravity-cli/antigravity-oauth-token"
    expect(pathFor("linux", path)).toBe(path)
    expect(pathFor("mac", path)).toBe(path)
    expect(pathFor("windows", path)).toBe("%USERPROFILE%\\.gemini\\antigravity-cli\\antigravity-oauth-token")
  })

  it("tells the file window apart from the browser's platform", () => {
    expect(detectOS({ userAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 15_0)" })).toBe("mac")
    expect(detectOS({ userAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64)" })).toBe("windows")
    expect(detectOS({ userAgent: "Mozilla/5.0 (X11; Linux x86_64)" })).toBe("linux")
    expect(detectOS({ userAgent: "Mozilla/5.0 (X11; Linux x86_64)", userAgentData: { platform: "macOS" } })).toBe("mac")
  })
})
