import { ArrowClockwise, ArrowSquareOut, CaretUpDown, Check, GithubLogo, Plus, SpinnerGap, X } from "@phosphor-icons/react"
import { useCallback, useRef, useState } from "react"

import { api } from "@/api/client"
import type { GitHubIssueSummary, GitHubIssuesResponse } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/optics/command"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/optics/popover"
import { readCache, writeCache } from "@/lib/cache"
import { DEFAULT_MAX_ISSUES, parseGitHubIssueRefInRepo, safeGitHubIssueURL } from "@/lib/github-issue"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

export type SelectedIssue = {
  ref: string
  url?: string
  title?: string
  state?: string
  author?: string
}

export function mergeDraftIssue(
  issues: SelectedIssue[],
  rawDraft: string,
  repo: string | undefined,
  maxIssues: number,
): { issues: SelectedIssue[]; error: string | null } {
  const trimmed = rawDraft.trim()
  if (!trimmed) return { issues, error: null }
  const parsed = parseGitHubIssueRefInRepo(trimmed, repo)
  if (parsed.error !== null) return { issues, error: parsed.error }

  const key = parsed.ref.ref.toLowerCase()
  if (issues.some((i) => i.ref.toLowerCase() === key)) {
    return { issues, error: null }
  }
  if (issues.length >= maxIssues) {
    return { issues, error: `You can attach up to ${maxIssues} GitHub issues.` }
  }
  return {
    issues: [...issues, { ref: parsed.ref.ref, url: parsed.ref.url }],
    error: null,
  }
}

type IssueStateFilter = "open" | "all"

export function IssuePicker({
  repo,
  issues,
  onChange,
  onCapChange,
  maxIssues = DEFAULT_MAX_ISSUES,
  draftValue,
  onDraftChange,
  inputId = "conversation-issue",
  label = "GitHub issue (optional)",
  externalError = null,
  disabled = false,
}: {
  repo?: string
  issues: SelectedIssue[]
  onChange: (next: SelectedIssue[]) => void
  onCapChange?: (repo: string, maxIssues: number) => void
  maxIssues?: number
  draftValue?: string
  onDraftChange?: (next: string) => void
  inputId?: string
  label?: string
  externalError?: string | null
  disabled?: boolean
}) {
  const cap = maxIssues > 0 ? maxIssues : DEFAULT_MAX_ISSUES
  const [internalDraft, setInternalDraft] = useState("")
  const draft = draftValue !== undefined ? draftValue : internalDraft
  const setDraft = useCallback(
    (next: string) => {
      if (onDraftChange) onDraftChange(next)
      else setInternalDraft(next)
    },
    [onDraftChange],
  )

  const [open, setOpen] = useState(false)
  const [issueState, setIssueState] = useState<IssueStateFilter>("open")
  const [loadedKey, setLoadedKey] = useState("")
  const [loadedIssues, setLoadedIssues] = useState<GitHubIssueSummary[]>([])
  const [serverMax, setServerMax] = useState<number | null>(null)
  const [loading, setLoading] = useState(false)
  const [authNotice, setAuthNotice] = useState<string | null>(null)
  const [fetchError, setFetchError] = useState<string | null>(null)
  const [localError, setLocalError] = useState<string | null>(null)
  const reqSeqRef = useRef(0)
  const abortRef = useRef<AbortController | null>(null)

  const currentKey = repo ? `${repo}:${issueState}` : ""
  const keyMatches = Boolean(currentKey && loadedKey === currentKey)
  const effectiveCap = !onCapChange && serverMax && serverMax > 0 && keyMatches ? serverMax : cap
  const visibleItems = keyMatches ? loadedIssues : []
  const shownAuthNotice = keyMatches ? authNotice : null
  const shownFetchError = keyMatches ? fetchError : null
  const atCap = issues.length >= effectiveCap
  const shownError = externalError ?? localError

  const applyIssuesResult = useCallback(
    (requestKey: string, targetRepo: string, res: GitHubIssuesResponse) => {
      setLoadedKey(requestKey)
      if (res.maxIssues > 0) {
        setServerMax(res.maxIssues)
        onCapChange?.(targetRepo, res.maxIssues)
      }
      if (!res.authenticated) {
        setLoadedIssues([])
        setAuthNotice(res.error || "Sign in with gh auth login to browse repository issues.")
      } else {
        setAuthNotice(null)
        setLoadedIssues(res.issues ?? [])
      }
    },
    [onCapChange],
  )

  const loadIssues = useCallback(
    async (targetRepo: string, state: IssueStateFilter, background = false) => {
      const requestKey = `${targetRepo}:${state}`
      const params = new URLSearchParams({ repo: targetRepo, state })
      const cacheKey = `/api/github/issues?${params.toString()}`
      const cached = readCache<GitHubIssuesResponse>(cacheKey)
      if (cached) {
        applyIssuesResult(requestKey, targetRepo, cached)
      }
      const seq = ++reqSeqRef.current
      abortRef.current?.abort()
      const controller = new AbortController()
      abortRef.current = controller

      if (!cached && !background) setLoading(true)
      setFetchError(null)
      try {
        const res = await api.get<GitHubIssuesResponse>(cacheKey, controller.signal)
        if (seq !== reqSeqRef.current || controller.signal.aborted) return
        writeCache(cacheKey, res)
        applyIssuesResult(requestKey, targetRepo, res)
      } catch (err) {
        if (seq !== reqSeqRef.current || controller.signal.aborted || (err instanceof DOMException && err.name === "AbortError")) return
        if (!cached) {
          setLoadedKey(requestKey)
          setAuthNotice(null)
          setFetchError(err instanceof Error ? err.message : "Could not load repository issues.")
        }
      } finally {
        if (seq === reqSeqRef.current) {
          setLoading(false)
        }
      }
    },
    [applyIssuesResult],
  )

  const handleOpenChange = (nextOpen: boolean) => {
    setOpen(nextOpen)
    if (nextOpen && repo) {
      void loadIssues(repo, issueState, loadedKey === currentKey)
    }
  }

  const switchState = (nextState: IssueStateFilter) => {
    setIssueState(nextState)
    if (repo) {
      void loadIssues(repo, nextState, loadedKey === `${repo}:${nextState}`)
    }
  }

  const findSummary = (ref: string): GitHubIssueSummary | undefined =>
    visibleItems.find((item) => item.ref.toLowerCase() === ref.toLowerCase())

  const addRefText = (raw: string): boolean => {
    const trimmed = raw.trim()
    if (!trimmed) {
      setLocalError(null)
      return false
    }
    const parsed = parseGitHubIssueRefInRepo(trimmed, repo)
    if (parsed.error !== null) {
      setLocalError(parsed.error)
      return false
    }
    const key = parsed.ref.ref.toLowerCase()
    if (issues.some((i) => i.ref.toLowerCase() === key)) {
      setLocalError(null)
      setDraft("")
      return true
    }
    if (atCap) {
      setLocalError(`You can attach up to ${effectiveCap} GitHub issues.`)
      return false
    }
    const summary = findSummary(parsed.ref.ref)
    onChange([
      ...issues,
      {
        ref: summary?.ref || parsed.ref.ref,
        url: summary?.url || parsed.ref.url,
        title: summary?.title,
        state: summary?.state,
        author: summary?.author,
      },
    ])
    setLocalError(null)
    setDraft("")
    return true
  }

  const toggleItem = (item: GitHubIssueSummary) => {
    const key = item.ref.toLowerCase()
    const exists = issues.some((i) => i.ref.toLowerCase() === key)
    if (exists) {
      setLocalError(null)
      onChange(issues.filter((i) => i.ref.toLowerCase() !== key))
      return
    }
    if (atCap) {
      setLocalError(`You can attach up to ${effectiveCap} GitHub issues.`)
      return
    }
    setLocalError(null)
    onChange([
      ...issues,
      {
        ref: item.ref,
        url: item.url,
        title: item.title,
        state: item.state,
        author: item.author,
      },
    ])
  }

  const removeIssue = (ref: string) => {
    const key = ref.toLowerCase()
    setLocalError(null)
    onChange(issues.filter((i) => i.ref.toLowerCase() !== key))
  }

  return (
    <div className="grid gap-1.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Label htmlFor={inputId} className="text-muted-foreground inline-flex items-center gap-1.5 text-xs font-medium">
          <GithubLogo className="size-3.5" aria-hidden />
          {label}
        </Label>
        <span className="text-muted-foreground text-xs tabular-nums">
          {issues.length} of {effectiveCap} {effectiveCap === 1 ? "issue" : "issues"}
        </span>
      </div>

      {issues.length > 0 && (
        <ul className="flex flex-wrap gap-1.5" aria-label="Selected GitHub issues">
          {issues.map((item) => {
            const href = safeGitHubIssueURL(item)
            return (
              <li
                key={item.ref}
                className="bg-muted/60 inline-flex max-w-full items-center gap-1.5 rounded-md border px-2 py-1 text-xs"
              >
                {href ? (
                  <Tip label={item.title || href}>
                    <a href={href} target="_blank" rel="noopener noreferrer" className="hover:underline inline-flex min-w-0 items-center gap-1 font-mono">
                      <span className="shrink-0">{item.ref}</span>
                      {item.title && <span className="text-muted-foreground truncate font-sans">{item.title}</span>}
                      <ArrowSquareOut className="text-muted-foreground size-3 shrink-0" aria-hidden />
                    </a>
                  </Tip>
                ) : (
                  <span className="inline-flex min-w-0 items-center gap-1 font-mono">
                    <span className="shrink-0">{item.ref}</span>
                    {item.title && <span className="text-muted-foreground truncate font-sans">{item.title}</span>}
                  </span>
                )}
                {!disabled && (
                  <button
                    type="button"
                    aria-label={`Remove ${item.ref}`}
                    onClick={() => removeIssue(item.ref)}
                    className="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 rounded p-0.5 outline-none focus-visible:ring-2"
                  >
                    <X className="size-3" aria-hidden />
                  </button>
                )}
              </li>
            )
          })}
        </ul>
      )}

      <div className="flex flex-wrap items-center gap-2">
        <div className="flex min-w-0 flex-1 items-center gap-1.5">
          <Input
            id={inputId}
            value={draft}
            disabled={disabled}
            aria-invalid={Boolean(shownError)}
            aria-describedby={shownError ? `${inputId}-error` : undefined}
            onChange={(e) => {
              setDraft(e.target.value)
              setLocalError(null)
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter" && draft.trim()) {
                e.preventDefault()
                if (e.nativeEvent.isComposing || e.keyCode === 229) return
                addRefText(draft)
              }
            }}
            placeholder={repo ? `#123, ${repo}#123, or issue URL` : "owner/repo#123 or https://github.com/owner/repo/issues/123"}
            autoComplete="off"
            className="font-mono text-xs sm:text-sm"
          />
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={disabled || !draft.trim() || atCap}
            onClick={() => addRefText(draft)}
            aria-label="Add issue"
          >
            <Plus className="size-3.5" aria-hidden />
            Add
          </Button>
        </div>

        {repo && (
          <Popover open={open} onOpenChange={handleOpenChange}>
            <PopoverTrigger
              render={
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  role="combobox"
                  aria-expanded={open}
                  aria-label="Browse repository issues"
                  disabled={disabled}
                  className="shrink-0 gap-1.5"
                />
              }
            >
              <GithubLogo className="size-3.5 shrink-0" aria-hidden />
              <span>Browse issues</span>
              <CaretUpDown className="text-muted-foreground size-3 shrink-0" aria-hidden />
            </PopoverTrigger>
            <PopoverContent align="end" className="w-96 max-w-[calc(100vw-2rem)] p-0">
              <div className="flex items-center justify-between gap-2 border-b px-2.5 py-2">
                <div className="flex items-center gap-1" role="group" aria-label="Issue state filter">
                  <Button
                    type="button"
                    size="xs"
                    variant={issueState === "open" ? "secondary" : "ghost"}
                    onClick={() => switchState("open")}
                  >
                    Open
                  </Button>
                  <Button
                    type="button"
                    size="xs"
                    variant={issueState === "all" ? "secondary" : "ghost"}
                    onClick={() => switchState("all")}
                  >
                    All
                  </Button>
                </div>
                <button
                  type="button"
                  aria-label="Refresh issues"
                  aria-busy={loading}
                  disabled={loading}
                  onClick={() => void loadIssues(repo, issueState)}
                  className="text-muted-foreground hover:text-foreground inline-flex items-center gap-1 rounded px-1.5 py-1 text-xs disabled:opacity-50"
                >
                  <ArrowClockwise className={cn("size-3.5", loading && "animate-spin")} aria-hidden />
                  Refresh
                </button>
              </div>
              <Command>
                <CommandInput placeholder={`Filter issues in ${repo}…`} />
                <CommandList className="max-h-72">
                  {loading && (
                    <div className="text-muted-foreground flex items-center gap-2 px-3 py-2 text-xs">
                      <SpinnerGap className="size-3.5 animate-spin" aria-hidden />
                      <span>Loading GitHub issues…</span>
                    </div>
                  )}
                  {shownAuthNotice && (
                    <div className="bg-muted/50 text-muted-foreground mx-2 my-1.5 flex items-start justify-between gap-2 rounded-md border px-2.5 py-2 text-xs">
                      <span>{shownAuthNotice}</span>
                      <button
                        type="button"
                        onClick={() => void loadIssues(repo, issueState)}
                        className="text-foreground hover:underline shrink-0 font-medium"
                      >
                        Retry
                      </button>
                    </div>
                  )}
                  {shownFetchError && (
                    <div className="bg-destructive/10 text-destructive mx-2 my-1.5 flex items-center justify-between gap-2 rounded-md border px-2.5 py-2 text-xs">
                      <span>{shownFetchError}</span>
                      <button
                        type="button"
                        onClick={() => void loadIssues(repo, issueState)}
                        className="inline-flex items-center gap-1 font-medium underline"
                      >
                        <ArrowClockwise className="size-3" aria-hidden /> Retry
                      </button>
                    </div>
                  )}
                  <CommandEmpty>No matching issues in {repo}.</CommandEmpty>
                  {visibleItems.length > 0 && (
                    <CommandGroup heading={`Issues (${repo})`}>
                      {visibleItems.map((item) => {
                        const selected = issues.some((i) => i.ref.toLowerCase() === item.ref.toLowerCase())
                        const blocked = atCap && !selected
                        return (
                          <CommandItem
                            key={item.ref}
                            value={`#${item.number} ${item.ref} ${item.title} ${item.author ?? ""} ${item.labels?.join(" ") ?? ""}`}
                            disabled={blocked}
                            onSelect={() => toggleItem(item)}
                          >
                            <Check className={cn("size-3.5 shrink-0", selected ? "opacity-100" : "opacity-0")} aria-hidden />
                            <div className="min-w-0 flex-1">
                              <div className="flex items-center gap-1.5">
                                <span className="text-muted-foreground shrink-0 font-mono text-xs">#{item.number}</span>
                                <span className="truncate text-xs font-medium">{item.title}</span>
                                {item.state === "closed" && (
                                  <Badge variant="outline" className="px-1 py-0 text-[0.625rem]">
                                    closed
                                  </Badge>
                                )}
                              </div>
                              {(item.author || (item.labels && item.labels.length > 0)) && (
                                <p className="text-muted-foreground truncate text-[0.6875rem]">
                                  {item.author ? `@${item.author}` : ""}
                                  {item.author && item.labels && item.labels.length > 0 ? " · " : ""}
                                  {item.labels?.slice(0, 3).join(", ")}
                                </p>
                              )}
                            </div>
                          </CommandItem>
                        )
                      })}
                    </CommandGroup>
                  )}
                </CommandList>
              </Command>
              {atCap && (
                <p className="text-muted-foreground border-t px-3 py-1.5 text-[0.6875rem]">
                  Limit reached ({effectiveCap} issues). Deselect one to add another.
                </p>
              )}
            </PopoverContent>
          </Popover>
        )}
      </div>

      {shownError && (
        <p id={`${inputId}-error`} role="alert" className="text-danger text-xs">
          {shownError}
        </p>
      )}
      <p className="text-muted-foreground text-xs">
        GitHub issues are starting context and may leave details open — the Context creator asks clarifying questions before planning. You can update attached issues later until confirmation.
      </p>
    </div>
  )
}
