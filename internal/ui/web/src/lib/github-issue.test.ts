import { describe, expect, test } from "vite-plus/test"

import { parseGitHubIssueRefInRepo, resolveSources, revalidateIssueDraft, safeGitHubIssueURL, validateIssueRef } from "@/lib/github-issue"

describe("GitHub issue reference validation", () => {
  test("accepts empty input, shorthand owner/repo#N, and GitHub issue URLs", () => {
    expect(validateIssueRef("")).toBeNull()
    expect(validateIssueRef("   ")).toBeNull()
    expect(validateIssueRef("acme/shop#42")).toBeNull()
    expect(validateIssueRef("org-1/my.repo_v2#7")).toBeNull()
    expect(validateIssueRef("https://github.com/acme/shop/issues/42")).toBeNull()
    expect(validateIssueRef("https://www.github.com/acme/shop/issues/42/")).toBeNull()
    expect(validateIssueRef("https://github.com/acme/shop/issues/42#issuecomment-100")).toBeNull()
  })

  test("rejects pull request URLs, custom ports, and malformed references", () => {
    expect(validateIssueRef("https://github.com/acme/shop/pull/42")).toMatch(/pull request/i)
    expect(validateIssueRef("https://github.com/acme/shop/pulls/42")).toMatch(/pull request/i)
    expect(validateIssueRef("https://github.com:8443/acme/shop/issues/42")).toMatch(/owner\/repo#123/i)
    expect(validateIssueRef("#42")).toMatch(/owner\/repo#123/i)
    expect(validateIssueRef("acme/shop#0")).toMatch(/owner\/repo#123/i)
    expect(validateIssueRef("http://github.com/acme/shop/issues/42")).toMatch(/owner\/repo#123/i)
    expect(validateIssueRef("https://gitlab.com/acme/shop/-/issues/42")).toMatch(/owner\/repo#123/i)
    expect(validateIssueRef("https://github.com/acme/shop/issues/new")).toMatch(/owner\/repo#123/i)
  })
})

describe("parseGitHubIssueRefInRepo", () => {
  test("accepts #N and bare numbers when a repo is scoped and canonicalizes refs", () => {
    const res = parseGitHubIssueRefInRepo("#42", "acme/shop")
    expect(res.error).toBeNull()
    expect(res.ref).toEqual({
      owner: "acme",
      repo: "shop",
      slug: "acme/shop",
      number: 42,
      ref: "acme/shop#42",
      url: "https://github.com/acme/shop/issues/42",
    })
    expect(parseGitHubIssueRefInRepo("15", "acme/shop").ref?.ref).toBe("acme/shop#15")
    expect(parseGitHubIssueRefInRepo("https://github.com/acme/shop/issues/99?w=1", "Acme/Shop").ref?.ref).toBe("acme/shop#99")
  })

  test("rejects cross-repo references when a repo is scoped", () => {
    const res = parseGitHubIssueRefInRepo("other/repo#12", "acme/shop")
    expect(res.ref).toBeNull()
    expect(res.error).toMatch(/different repository.*acme\/shop/i)
    expect(parseGitHubIssueRefInRepo("https://github.com/other/repo/issues/12", "acme/shop").error).toMatch(/different repository/i)
  })

  test("resolves sources and revalidates draft errors", () => {
    expect(resolveSources([{ ref: "acme/shop#1" }, { ref: "acme/shop#2" }], { ref: "acme/shop#1" })).toHaveLength(2)
    expect(resolveSources([], { ref: "acme/shop#1" })).toEqual([{ ref: "acme/shop#1" }])
    expect(revalidateIssueDraft("", "err")).toBeNull()
    expect(revalidateIssueDraft("acme/shop#1", null)).toBeNull()
    expect(revalidateIssueDraft("bad", "err")).toMatch(/owner\/repo#123/i)
  })
})

describe("safeGitHubIssueURL", () => {
  test("returns sanitized GitHub issue URLs and rejects unsafe schemes", () => {
    expect(safeGitHubIssueURL({ ref: "acme/shop#42", url: "https://github.com/acme/shop/issues/42" })).toBe(
      "https://github.com/acme/shop/issues/42",
    )
    expect(safeGitHubIssueURL({ ref: "acme/shop#42" })).toBe("https://github.com/acme/shop/issues/42")
    expect(safeGitHubIssueURL({ ref: "acme/shop#42", url: "javascript:alert(1)" })).toBe(
      "https://github.com/acme/shop/issues/42",
    )
    expect(safeGitHubIssueURL({ ref: "bad-ref", url: "javascript:alert(1)" })).toBeNull()
    expect(safeGitHubIssueURL(null)).toBeNull()
  })
})
