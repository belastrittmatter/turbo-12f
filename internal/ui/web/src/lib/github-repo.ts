import type { RequestRepository } from "@/api/types"

const namePart = /^[A-Za-z0-9_.-]+$/
const shortRef = /^([A-Za-z0-9_.-]+)\/([A-Za-z0-9_.-]+)$/
const sshRef = /^git@github\.com:([A-Za-z0-9_.-]+)\/([A-Za-z0-9_.-]+?)(?:\.git)?\/?$/
const invalidMsg = "Enter a GitHub repository like owner/repo or https://github.com/owner/repo."

export type ParsedGitHubRepoRef = {
  owner: string
  name: string
  slug: string
  url: string
}

function validPart(s: string | undefined): s is string {
  return typeof s === "string" && namePart.test(s) && !s.startsWith("-") && s !== "." && s !== ".."
}

function stripGitSuffix(s: string): string {
  return s.endsWith(".git") ? s.slice(0, -4) : s
}

export function parseGitHubRepoRef(raw: string): ParsedGitHubRepoRef {
  const s = raw.trim()
  if (!s) throw new Error(invalidMsg)

  const ssh = sshRef.exec(s)
  if (ssh) {
    const [, owner, rawName] = ssh
    const name = stripGitSuffix(rawName ?? "")
    if (!validPart(owner) || !validPart(name)) throw new Error(invalidMsg)
    const slug = `${owner}/${name}`
    return { owner, name, slug, url: `https://github.com/${slug}` }
  }

  if (s.includes("://") || /^github\.com\//i.test(s) || /^www\.github\.com\//i.test(s)) {
    const target = s.includes("://") ? s : `https://${s}`
    let parsed: URL
    try {
      parsed = new URL(target)
    } catch {
      throw new Error(invalidMsg)
    }
    const host = parsed.host.toLowerCase()
    if (parsed.protocol !== "https:" || (host !== "github.com" && host !== "www.github.com") || parsed.username || parsed.password) {
      throw new Error(invalidMsg)
    }
    const parts = parsed.pathname.replace(/^\/+|\/+$/g, "").split("/").filter(Boolean)
    if (parts.length >= 3 && (parts[2] === "issues" || parts[2] === "pull" || parts[2] === "pulls") && validPart(parts[0]) && validPart(parts[1])) {
      throw new Error("Enter a GitHub repository URL or owner/repo, not an issue or pull request URL.")
    }
    if (parts.length !== 2) throw new Error(invalidMsg)
    const owner = parts[0] ?? ""
    const name = stripGitSuffix(parts[1] ?? "")
    if (!validPart(owner) || !validPart(name)) throw new Error(invalidMsg)
    const slug = `${owner}/${name}`
    return { owner, name, slug, url: `https://github.com/${slug}` }
  }

  const clean = stripGitSuffix(s.replace(/\/+$/, ""))
  const short = shortRef.exec(clean)
  if (short) {
    const [, owner, name] = short
    if (!validPart(owner) || !validPart(name)) throw new Error(invalidMsg)
    const slug = `${owner}/${name}`
    return { owner, name, slug, url: `https://github.com/${slug}` }
  }

  throw new Error(invalidMsg)
}

export function safeGitHubRepoURL(repo?: Partial<RequestRepository> | null): string | null {
  if (!repo) return null
  if (repo.url) {
    try {
      const parsed = new URL(repo.url)
      if (parsed.protocol === "https:") {
        return parseGitHubRepoRef(repo.url).url
      }
    } catch {
      return null
    }
    return null
  }
  if (repo.slug) {
    try {
      return parseGitHubRepoRef(repo.slug).url
    } catch {
      return null
    }
  }
  return null
}
