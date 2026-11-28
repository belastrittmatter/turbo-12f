import type { RequestSource } from "@/api/types"

export const DEFAULT_MAX_ISSUES = 5

export type ParsedIssueRef = {
  owner: string
  repo: string
  slug: string
  number: number
  ref: string
  url: string
}

const namePart = /^[A-Za-z0-9_.-]+$/
const positiveInt = /^[1-9][0-9]*$/
const shortRef = /^([A-Za-z0-9_.-]+)\/([A-Za-z0-9_.-]+)#([1-9][0-9]*)$/
const bareNumberRef = /^#?([1-9][0-9]*)$/
const invalidMsg = "Enter a GitHub issue reference like owner/repo#123 or https://github.com/owner/repo/issues/123."

function validPart(s: string | undefined): s is string {
  return typeof s === "string" && namePart.test(s) && s !== "." && s !== ".."
}

function buildParsedRef(owner: string, repo: string, numStr: string): ParsedIssueRef {
  const slug = `${owner}/${repo}`
  return {
    owner,
    repo,
    slug,
    number: Number.parseInt(numStr, 10),
    ref: `${slug}#${numStr}`,
    url: `https://github.com/${slug}/issues/${numStr}`,
  }
}

export function parseGitHubIssueRefInRepo(
  raw: string,
  defaultRepo?: string,
): { ref: ParsedIssueRef; error: null } | { ref: null; error: string } {
  const s = raw.trim()
  if (!s) return { ref: null, error: invalidMsg }

  let parsed: ParsedIssueRef | null = null
  const short = shortRef.exec(s)
  if (short && validPart(short[1]) && validPart(short[2]) && short[3]) {
    parsed = buildParsedRef(short[1], short[2], short[3])
  } else if (s.includes("://") || /^github\.com\//i.test(s) || /^www\.github\.com\//i.test(s)) {
    let url: URL
    try {
      url = new URL(s)
    } catch {
      return { ref: null, error: invalidMsg }
    }
    const host = url.host.toLowerCase()
    if (url.protocol !== "https:" || (host !== "github.com" && host !== "www.github.com") || url.username || url.password) {
      return { ref: null, error: invalidMsg }
    }
    const [owner, repo, kind, num, ...rest] = url.pathname.replace(/^\/+|\/+$/g, "").split("/")
    if ((kind === "pull" || kind === "pulls") && validPart(owner) && validPart(repo)) {
      return {
        ref: null,
        error: "Pull requests are not supported. Enter a GitHub issue URL (https://github.com/owner/repo/issues/123) or owner/repo#123.",
      }
    }
    if (rest.length > 0 || kind !== "issues" || !validPart(owner) || !validPart(repo) || !num || !positiveInt.test(num)) {
      return { ref: null, error: invalidMsg }
    }
    parsed = buildParsedRef(owner, repo, num)
  } else if (defaultRepo?.trim()) {
    const bare = bareNumberRef.exec(s)
    if (bare?.[1]) {
      const parts = defaultRepo.trim().split("/")
      if (parts.length === 2 && validPart(parts[0]) && validPart(parts[1])) {
        parsed = buildParsedRef(parts[0], parts[1], bare[1])
      }
    }
  }

  if (!parsed) return { ref: null, error: invalidMsg }

  const expected = defaultRepo?.trim()
  if (expected && parsed.slug.toLowerCase() !== expected.toLowerCase()) {
    return {
      ref: null,
      error: `Issue ${parsed.ref} belongs to a different repository than ${expected}.`,
    }
  }
  return { ref: parsed, error: null }
}

export function validateIssueRef(raw: string): string | null {
  if (!raw.trim()) return null
  return parseGitHubIssueRefInRepo(raw).error
}

export function revalidateIssueDraft(next: string, currentError: string | null, repo?: string): string | null {
  if (!currentError) return null
  const trimmed = next.trim()
  return trimmed ? parseGitHubIssueRefInRepo(trimmed, repo).error : null
}

export function resolveSources(sources?: RequestSource[] | null, source?: RequestSource | null): RequestSource[] {
  if (sources && sources.length > 0) return sources
  if (source) return [source]
  return []
}

export function safeGitHubIssueURL(source?: Partial<RequestSource> | null): string | null {
  if (!source) return null
  if (source.url && validateIssueRef(source.url) === null) {
    try {
      const parsed = new URL(source.url)
      if (parsed.protocol === "https:") return parsed.toString()
    } catch {
      return null
    }
  }
  if (source.ref) {
    const short = shortRef.exec(source.ref.trim())
    if (short && validPart(short[1]) && validPart(short[2]) && short[3]) {
      return `https://github.com/${short[1]}/${short[2]}/issues/${short[3]}`
    }
  }
  return null
}
