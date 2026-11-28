import { expect, test } from "vite-plus/test"

import { parseGitHubRepoRef, safeGitHubRepoURL } from "@/lib/github-repo"

test("parseGitHubRepoRef accepts slug, HTTPS URL, and SSH URL", () => {
  expect(parseGitHubRepoRef("acme/shop-web")).toEqual({
    owner: "acme",
    name: "shop-web",
    slug: "acme/shop-web",
    url: "https://github.com/acme/shop-web",
  })
  expect(parseGitHubRepoRef("https://github.com/acme/shop-web.git/")).toEqual({
    owner: "acme",
    name: "shop-web",
    slug: "acme/shop-web",
    url: "https://github.com/acme/shop-web",
  })
  expect(parseGitHubRepoRef("github.com/acme/shop-web")).toEqual({
    owner: "acme",
    name: "shop-web",
    slug: "acme/shop-web",
    url: "https://github.com/acme/shop-web",
  })
  expect(parseGitHubRepoRef("git@github.com:acme/shop-web.git")).toEqual({
    owner: "acme",
    name: "shop-web",
    slug: "acme/shop-web",
    url: "https://github.com/acme/shop-web",
  })
})

test("parseGitHubRepoRef rejects issue/PR URLs, empty input, ports, leading hyphens, and non-GitHub hosts", () => {
  expect(() => parseGitHubRepoRef("")).toThrow(/GitHub repository/)
  expect(() => parseGitHubRepoRef("https://github.com/acme/shop/issues/42")).toThrow(/not an issue or pull request/)
  expect(() => parseGitHubRepoRef("https://github.com/acme/shop/pull/42")).toThrow(/not an issue or pull request/)
  expect(() => parseGitHubRepoRef("https://gitlab.com/acme/shop")).toThrow(/GitHub repository/)
  expect(() => parseGitHubRepoRef("https://github.com:8443/acme/shop")).toThrow(/GitHub repository/)
  expect(() => parseGitHubRepoRef("-acme/shop")).toThrow(/GitHub repository/)
  expect(() => parseGitHubRepoRef("acme/-shop")).toThrow(/GitHub repository/)
  expect(() => parseGitHubRepoRef("git@github.com:acme/.git")).toThrow(/GitHub repository/)
  expect(() => parseGitHubRepoRef("javascript:alert(1)")).toThrow(/GitHub repository/)
})

test("safeGitHubRepoURL rejects javascript URLs and falls back safely to slug", () => {
  expect(safeGitHubRepoURL({ slug: "acme/shop", url: "javascript:alert(1)" })).toBeNull()
  expect(safeGitHubRepoURL({ slug: "acme/shop", url: "https://github.com/acme/shop" })).toBe("https://github.com/acme/shop")
  expect(safeGitHubRepoURL({ slug: "acme/shop" })).toBe("https://github.com/acme/shop")
})
