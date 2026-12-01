import { ArrowClockwise, CaretDown, CaretUpDown, Check, Folder, GithubLogo, Lock, Plus, X } from "@phosphor-icons/react"
import { useCallback, useEffect, useRef, useState } from "react"
import { Link } from "react-router"

import { api } from "@/api/client"
import type { GitHubRepo, GitHubReposResponse } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/optics/command"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/optics/popover"
import { readCache, writeCache } from "@/lib/cache"
import { LanguageBar, LanguageMark, repoLanguages } from "@/components/language-mark"
import { parseGitHubRepoRef } from "@/lib/github-repo"
import { formatAgoAt } from "@/lib/format"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

export type RepoTarget =
  | { kind: "none" }
  | { kind: "project"; project: string; repo?: string }
  | { kind: "repo"; repo: string; project?: string }

export function repoTargetLabel(target: RepoTarget): string {
  switch (target.kind) {
    case "none":
      return "New project"
    case "repo":
      return target.repo
    case "project":
      return target.project || "Select project"
  }
}

export function RepoPicker({
  target,
  onChange,
  projects,
  projectRepos,
  canConnect,
  disabled = false,
  variant = "field",
  pasteText: pasteTextProp,
  onPasteTextChange,
  pasteError: pasteErrorProp,
  onPasteErrorChange,
  onConnectProject,
  onCreateProject,
}: {
  target: RepoTarget
  onChange: (next: RepoTarget) => void
  projects: string[]
  projectRepos?: Record<string, string>
  canConnect: boolean
  disabled?: boolean
  variant?: "field" | "inline"
  pasteText?: string
  onPasteTextChange?: (next: string) => void
  pasteError?: string | null
  onPasteErrorChange?: (next: string | null) => void
  onConnectProject?: () => void
  onCreateProject?: () => void
}) {
  const [open, setOpen] = useState(false)
  const initialCache = canConnect ? readCache<GitHubReposResponse>("/api/github/repos") : null
  const [repos, setRepos] = useState<GitHubRepo[]>(() => (initialCache?.authenticated ? (initialCache.repos ?? []) : []))
  const [loaded, setLoaded] = useState(() => initialCache !== null)
  const [loading, setLoading] = useState(false)
  const [authNotice, setAuthNotice] = useState<string | null>(() =>
    initialCache && !initialCache.authenticated ? initialCache.error || "Connect GitHub under Your connections to browse your repositories." : null,
  )
  const [fetchError, setFetchError] = useState<string | null>(null)
  const [internalPasteText, setInternalPasteText] = useState("")
  const [internalPasteError, setInternalPasteError] = useState<string | null>(null)
  const reqSeq = useRef(0)
  const abortRef = useRef<AbortController | null>(null)

  const pasteText = pasteTextProp ?? internalPasteText
  const setPasteText = useCallback(
    (next: string) => {
      if (pasteTextProp === undefined) setInternalPasteText(next)
      onPasteTextChange?.(next)
    },
    [onPasteTextChange, pasteTextProp],
  )
  const pasteError = pasteErrorProp !== undefined ? pasteErrorProp : internalPasteError
  const setPasteError = useCallback(
    (next: string | null) => {
      if (pasteErrorProp === undefined) setInternalPasteError(next)
      onPasteErrorChange?.(next)
    },
    [onPasteErrorChange, pasteErrorProp],
  )

  useEffect(
    () => () => {
      abortRef.current?.abort()
    },
    [],
  )

  const applyReposResult = useCallback((res: GitHubReposResponse) => {
    setLoaded(true)
    if (!res.authenticated) {
      setRepos([])
      setAuthNotice(res.error || "Connect GitHub under Your connections to browse your repositories.")
    } else {
      setAuthNotice(null)
      setRepos(res.repos ?? [])
    }
  }, [])

  const loadRepos = useCallback(
    async (background = false) => {
      if (!canConnect) return
      const cached = readCache<GitHubReposResponse>("/api/github/repos")
      if (cached) {
        applyReposResult(cached)
      }
      abortRef.current?.abort()
      const controller = new AbortController()
      abortRef.current = controller
      const seq = ++reqSeq.current
      if (!background || !cached) setLoading(true)
      setFetchError(null)
      try {
        const res = await api.get<GitHubReposResponse>("/api/github/repos", controller.signal)
        if (seq !== reqSeq.current) return
        writeCache("/api/github/repos", res)
        applyReposResult(res)
      } catch (err) {
        if (err instanceof DOMException && err.name === "AbortError") return
        if (seq !== reqSeq.current) return
        setLoaded(true)
        if (!cached) {
          setAuthNotice(null)
          setFetchError(err instanceof Error ? err.message : "Could not load GitHub repositories.")
        }
      } finally {
        if (seq === reqSeq.current) {
          setLoading(false)
        }
      }
    },
    [applyReposResult, canConnect],
  )

  const handleOpenChange = (nextOpen: boolean) => {
    setOpen(nextOpen)
    if (nextOpen && canConnect && !loading) {
      void loadRepos(loaded)
    }
  }

  const fallbackTarget = (): RepoTarget => {
    const first = projects[0]
    if (first) return { kind: "project", project: first, repo: projectRepos?.[first] }
    return { kind: "none" }
  }

  const findConnectedProject = (slug: string): string | undefined => {
    const lower = slug.toLowerCase()
    for (const name of projects) {
      if (projectRepos?.[name]?.toLowerCase() === lower) return name
    }
    return undefined
  }

  const applyPastedRepo = (rawValue: string): boolean => {
    const trimmed = rawValue.trim()
    if (!trimmed) {
      setPasteError(null)
      return false
    }
    try {
      const parsed = parseGitHubRepoRef(trimmed)
      onChange({ kind: "repo", repo: parsed.slug, project: findConnectedProject(parsed.slug) })
      setPasteText("")
      setPasteError(null)
      return true
    } catch (err) {
      setPasteError(err instanceof Error ? err.message : "Enter a valid GitHub repository.")
      return false
    }
  }

  const connectedSet = new Set(projects)
  const visibleGitHubRepos = canConnect
    ? repos.filter((r) => !(r.connectedProject && connectedSet.has(r.connectedProject)))
    : []

  const targetHasGitHub = target.kind === "repo" || (target.kind === "project" && Boolean(target.repo))

  const inline = variant === "inline"

  const applyAndMaybeClose = (rawValue: string): boolean => {
    const ok = applyPastedRepo(rawValue)
    if (ok && inline) setOpen(false)
    return ok
  }

  const pasteControls = canConnect ? (
    <div className={cn("flex items-center gap-1.5", inline ? "min-w-0 flex-1" : "min-w-0 flex-1 sm:min-w-60")}>
      <Input
        aria-label="Paste GitHub repository"
        value={pasteText}
        disabled={disabled}
        aria-invalid={Boolean(pasteError)}
        onChange={(e) => {
          setPasteText(e.target.value)
          if (pasteError) setPasteError(null)
        }}
        onPaste={(e) => {
          const pasted = e.clipboardData.getData("text")
          if (!pasted) return
          try {
            parseGitHubRepoRef(pasted)
            e.preventDefault()
            applyAndMaybeClose(pasted)
          } catch {
            return
          }
        }}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault()
            if (e.nativeEvent.isComposing || e.keyCode === 229) return
            applyAndMaybeClose(pasteText)
          }
        }}
        onBlur={() => {
          if (pasteText.trim()) applyAndMaybeClose(pasteText)
        }}
        placeholder="Or paste owner/repo or GitHub repo URL"
        autoComplete="off"
        className={cn("font-mono text-xs", inline && "h-8")}
      />
      <Button
        type="button"
        variant="secondary"
        size={inline ? "xs" : "sm"}
        disabled={disabled || !pasteText.trim()}
        onClick={() => applyAndMaybeClose(pasteText)}
      >
        Use repo
      </Button>
    </div>
  ) : null

  const popover = (
    <Popover open={open} onOpenChange={handleOpenChange}>
      <Tip label={inline ? repoTargetLabel(target) : undefined}>
        <PopoverTrigger
          render={
            inline ? (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                role="combobox"
                aria-expanded={open}
                aria-label="Project"
                disabled={disabled}
                className="text-foreground hover:bg-muted/80 h-7 max-w-44 justify-start gap-1.5 rounded-md px-2 font-mono text-xs font-medium sm:max-w-60"
              />
            ) : (
              <Button
                type="button"
                variant="outline"
                role="combobox"
                aria-expanded={open}
                aria-labelledby="project-label"
                disabled={disabled}
                className="w-full justify-between font-mono text-xs sm:w-64 sm:text-sm"
              />
            )
          }
        >
          {inline ? (
            <>
              {target.kind === "repo" ? (
                <GithubLogo className="size-3.5 shrink-0" aria-hidden />
              ) : (
                <Folder className="size-3.5 shrink-0" aria-hidden />
              )}
              <span className="min-w-0 truncate">{repoTargetLabel(target)}</span>
              <CaretDown className="text-muted-foreground size-3 shrink-0 opacity-70" aria-hidden />
            </>
          ) : (
            <>
              <span className="flex min-w-0 items-center gap-1.5 truncate">
                {targetHasGitHub && <GithubLogo className="size-3.5 shrink-0" aria-hidden />}
                <span className="truncate">{repoTargetLabel(target)}</span>
              </span>
              <CaretUpDown className="text-muted-foreground ml-2 size-3.5 shrink-0" aria-hidden />
            </>
          )}
        </PopoverTrigger>
      </Tip>
      <PopoverContent
        align="start"
        side="bottom"
        sideOffset={6}
        collisionAvoidance={{ side: "none" }}
        className="w-[min(28rem,calc(100vw-2rem))] max-h-[min(32rem,var(--available-height,32rem))] overflow-hidden p-0"
      >
        <Command className="rounded-lg">
          <CommandInput
            placeholder="Search projects or GitHub repos…"
            endAdornment={
              canConnect ? (
                <Tip label="Refresh GitHub repositories">
                  <button
                    type="button"
                    disabled={loading}
                    aria-label="Refresh repositories"
                    aria-busy={loading}
                    onClick={() => void loadRepos(false)}
                    className="text-muted-foreground hover:text-foreground hover:bg-muted -mr-1 grid size-6 shrink-0 place-items-center rounded-md transition-colors disabled:opacity-50"
                  >
                    <ArrowClockwise className={cn("size-3.5", loading && "animate-spin")} aria-hidden />
                  </button>
                </Tip>
              ) : undefined
            }
          />
          <CommandList className="max-h-[340px] min-h-[180px]">
            {authNotice && (
              <div className="bg-muted/50 text-muted-foreground mx-2 my-1.5 flex items-start justify-between gap-2 rounded-md border px-2.5 py-2 text-xs">
                <span>{authNotice}</span>
                <div className="flex shrink-0 items-center gap-2">
                  <Link
                    to="/connections"
                    onClick={() => setOpen(false)}
                    className="text-foreground font-medium underline underline-offset-2"
                  >
                    Connect GitHub
                  </Link>
                  <button
                    type="button"
                    disabled={loading}
                    onClick={() => void loadRepos(false)}
                    className="text-foreground shrink-0 font-medium hover:underline disabled:opacity-50"
                  >
                    Retry
                  </button>
                </div>
              </div>
            )}
            {fetchError && (
              <div className="bg-danger/10 text-danger mx-2 my-1.5 flex items-center justify-between gap-2 rounded-md border px-2.5 py-2 text-xs">
                <span>{fetchError}</span>
                <button
                  type="button"
                  disabled={loading}
                  onClick={() => void loadRepos(false)}
                  className="inline-flex items-center gap-1 font-medium underline disabled:opacity-50"
                >
                  <ArrowClockwise className="size-3" aria-hidden /> Retry
                </button>
              </div>
            )}
            {!loading && !authNotice && !fetchError && <CommandEmpty>No matching project or repository.</CommandEmpty>}
            {(projects.length > 0 || canConnect) && (
              <CommandGroup heading="New">
                <CommandItem
                  value="new project auto suggested name"
                  className="gap-2 py-1"
                  onSelect={() => {
                    onChange({ kind: "none" })
                    setPasteError(null)
                    setOpen(false)
                  }}
                >
                  <Check className={cn("size-3.5 shrink-0", target.kind === "none" ? "opacity-100" : "opacity-0")} aria-hidden />
                  <div className="flex min-w-0 flex-1 items-baseline gap-2">
                    <span className="truncate text-xs font-medium">New project</span>
                    <span className="text-muted-foreground truncate text-xs">Created automatically; name its GitHub repo later</span>
                  </div>
                </CommandItem>
              </CommandGroup>
            )}
            {projects.length > 0 && (
              <CommandGroup heading="Your projects">
                {projects.map((p) => {
                  const repoSlug = projectRepos?.[p]
                  const selected = target.kind === "project" && target.project === p
                  return (
                    <CommandItem
                      key={`prod:${p}`}
                      value={`project ${p} ${repoSlug ?? ""}`}
                      className="gap-2 py-1"
                      onSelect={() => {
                        onChange({ kind: "project", project: p, repo: repoSlug })
                        setPasteError(null)
                        setOpen(false)
                      }}
                    >
                      <Check className={cn("size-3.5 shrink-0", selected ? "opacity-100" : "opacity-0")} aria-hidden />
                      <div className="flex min-w-0 flex-1 items-baseline gap-2">
                        <span className="truncate font-mono text-xs font-medium">{p}</span>
                        {repoSlug && <span className="text-muted-foreground truncate font-mono text-xs">{repoSlug}</span>}
                      </div>
                    </CommandItem>
                  )
                })}
              </CommandGroup>
            )}
            {canConnect && loading && repos.length === 0 && !authNotice && !fetchError && (
              <CommandGroup heading="GitHub repositories">
                <div className="space-y-1.5 px-2 py-1.5" aria-busy="true" aria-label="Loading GitHub repositories">
                  <div className="bg-muted h-7 animate-pulse rounded-md" />
                  <div className="bg-muted h-7 animate-pulse rounded-md opacity-80" />
                  <div className="bg-muted h-7 animate-pulse rounded-md opacity-60" />
                </div>
              </CommandGroup>
            )}
            {visibleGitHubRepos.length > 0 && (
              <CommandGroup heading={`GitHub repositories (${visibleGitHubRepos.length})`}>
                {visibleGitHubRepos.map((r) => {
                  const selected = target.kind === "repo" && target.repo.toLowerCase() === r.fullName.toLowerCase()
                  const languages = repoLanguages(r)
                  const updated = r.pushedAt ? formatAgoAt(r.pushedAt) : ""
                  return (
                    <CommandItem
                      key={`repo:${r.fullName}`}
                      value={`repo ${r.fullName} ${r.description ?? ""} ${languages.map((l) => l.name).join(" ")}`}
                      className="gap-2 py-1"
                      onSelect={() => {
                        onChange({ kind: "repo", repo: r.fullName, project: r.connectedProject })
                        setPasteError(null)
                        setOpen(false)
                      }}
                    >
                      <Check className={cn("size-3.5 shrink-0", selected ? "opacity-100" : "opacity-0")} aria-hidden />
                      <div className="min-w-0 flex-1">
                        <div className="flex min-w-0 items-center gap-1.5 font-mono text-xs">
                          <span className="min-w-0 truncate">
                            <span className="text-muted-foreground">{r.owner}/</span>
                            <span className="font-medium">{r.name}</span>
                          </span>
                          {r.private && <Lock className="size-3 shrink-0" aria-label="Private" />}
                          {r.archived && (
                            <Badge variant="outline" className="px-1 py-0 font-sans text-xs">
                              archived
                            </Badge>
                          )}
                        </div>
                        <div className="text-muted-foreground flex min-w-0 items-center gap-1 text-xs">
                          <span className="shrink-0">{r.private ? "Private" : "Public"}</span>
                          {updated && <span className="truncate">· updated {updated}</span>}
                        </div>
                      </div>
                      {languages.length > 0 && (
                        <div className="grid w-24 shrink-0 gap-1" data-testid="repo-languages">
                          <div className="flex items-center justify-end gap-0.5">
                            {languages.map((l) => (
                              <LanguageMark key={l.name} language={l} className="size-3.5" />
                            ))}
                          </div>
                          <LanguageBar languages={languages} />
                        </div>
                      )}
                    </CommandItem>
                  )
                })}
              </CommandGroup>
            )}
          </CommandList>
        </Command>
        {canConnect && (onCreateProject || onConnectProject) && (
          <div className={cn("bg-muted/25 grid gap-2 border-t p-2.5", onCreateProject && onConnectProject ? "grid-cols-2" : "grid-cols-1")}>
            {onCreateProject && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 w-full justify-center gap-1.5 text-xs font-medium"
                onClick={() => {
                  setPasteError(null)
                  setOpen(false)
                  onCreateProject()
                }}
              >
                <Plus className="size-3.5" aria-hidden />
                Create new project
              </Button>
            )}
            {onConnectProject && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 w-full justify-center gap-1.5 text-xs font-medium"
                onClick={() => {
                  setPasteError(null)
                  setOpen(false)
                  onConnectProject()
                }}
              >
                <GithubLogo className="size-3.5" aria-hidden />
                Connect repo
              </Button>
            )}
          </div>
        )}
        {inline && canConnect && (
          <div className="grid gap-1.5 border-t p-2">
            {pasteControls}
            {pasteError && (
              <p role="alert" className="text-danger text-xs">
                {pasteError}
              </p>
            )}
          </div>
        )}
      </PopoverContent>
    </Popover>
  )

  if (inline) {
    return popover
  }

  return (
    <div className="grid w-full gap-2">
      <div className="flex flex-wrap items-end gap-2">
        <div className="grid w-full gap-1.5 sm:w-auto">
          <Label id="project-label">On</Label>
          {popover}
        </div>
        {pasteControls}
      </div>

      {pasteError && (
        <p role="alert" className="text-danger text-xs">
          {pasteError}
        </p>
      )}

      {target.kind === "repo" && (
        <div className="text-muted-foreground flex flex-wrap items-center gap-2 text-xs">
          <Badge variant="outline" className="gap-1.5 font-mono">
            <GithubLogo className="size-3" aria-hidden />
            <span>{target.repo}</span>
            {target.project && <span className="text-muted-foreground">({target.project})</span>}
          </Badge>
          <button
            type="button"
            aria-label="Clear selected repository"
            disabled={disabled}
            onClick={() => onChange(fallbackTarget())}
            className="hover:text-foreground inline-flex items-center gap-0.5 underline underline-offset-2"
          >
            <X className="size-3" aria-hidden /> Clear
          </button>
        </div>
      )}
    </div>
  )
}
