import { ArrowClockwise, CaretDown, CaretUpDown, Check, Folder, GithubLogo, Lock, Plus, SpinnerGap, X } from "@phosphor-icons/react"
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
import { parseGitHubRepoRef } from "@/lib/github-repo"
import { cn } from "@/lib/utils"

export type RepoTarget =
  | { kind: "none" }
  | { kind: "product"; product: string; repo?: string }
  | { kind: "repo"; repo: string; product?: string }

export function repoTargetLabel(target: RepoTarget): string {
  switch (target.kind) {
    case "none":
      return "Select a product or repo"
    case "repo":
      return target.repo
    case "product":
      return target.product || "Select project"
  }
}

export function RepoPicker({
  target,
  onChange,
  products,
  productRepos,
  operator,
  disabled = false,
  variant = "field",
  pasteText: pasteTextProp,
  onPasteTextChange,
  pasteError: pasteErrorProp,
  onPasteErrorChange,
  onConnectProduct,
  onCreateProject,
}: {
  target: RepoTarget
  onChange: (next: RepoTarget) => void
  products: string[]
  productRepos?: Record<string, string>
  operator: boolean
  disabled?: boolean
  variant?: "field" | "inline"
  pasteText?: string
  onPasteTextChange?: (next: string) => void
  pasteError?: string | null
  onPasteErrorChange?: (next: string | null) => void
  onConnectProduct?: () => void
  onCreateProject?: () => void
}) {
  const [open, setOpen] = useState(false)
  const [repos, setRepos] = useState<GitHubRepo[]>([])
  const [loaded, setLoaded] = useState(false)
  const [loading, setLoading] = useState(false)
  const [authNotice, setAuthNotice] = useState<string | null>(null)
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

  const loadRepos = useCallback(async () => {
    if (!operator) return
    abortRef.current?.abort()
    const controller = new AbortController()
    abortRef.current = controller
    const seq = ++reqSeq.current
    setLoading(true)
    setFetchError(null)
    try {
      const res = await api.get<GitHubReposResponse>("/api/github/repos", controller.signal)
      if (seq !== reqSeq.current) return
      setLoaded(true)
      if (!res.authenticated) {
        setRepos([])
        setAuthNotice(res.error || "Sign in with gh auth login to browse your GitHub repositories.")
      } else {
        setAuthNotice(null)
        setRepos(res.repos ?? [])
      }
    } catch (err) {
      if (err instanceof DOMException && err.name === "AbortError") return
      if (seq !== reqSeq.current) return
      setLoaded(true)
      setAuthNotice(null)
      setFetchError(err instanceof Error ? err.message : "Could not load GitHub repositories.")
    } finally {
      if (seq === reqSeq.current) {
        setLoading(false)
      }
    }
  }, [operator])

  const handleOpenChange = (nextOpen: boolean) => {
    setOpen(nextOpen)
    if (nextOpen && operator && !loaded && !loading) {
      void loadRepos()
    }
  }

  const fallbackTarget = (): RepoTarget => {
    const first = products[0]
    if (first) return { kind: "product", product: first, repo: productRepos?.[first] }
    return { kind: "none" }
  }

  const findConnectedProduct = (slug: string): string | undefined => {
    const lower = slug.toLowerCase()
    for (const name of products) {
      if (productRepos?.[name]?.toLowerCase() === lower) return name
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
      onChange({ kind: "repo", repo: parsed.slug, product: findConnectedProduct(parsed.slug) })
      setPasteText("")
      setPasteError(null)
      return true
    } catch (err) {
      setPasteError(err instanceof Error ? err.message : "Enter a valid GitHub repository.")
      return false
    }
  }

  const connectedSet = new Set(products)
  const visibleGitHubRepos = operator
    ? repos.filter((r) => !(r.connectedProduct && connectedSet.has(r.connectedProduct)))
    : []

  const targetHasGitHub = target.kind === "repo" || (target.kind === "product" && Boolean(target.repo))

  const inline = variant === "inline"

  const applyAndMaybeClose = (rawValue: string): boolean => {
    const ok = applyPastedRepo(rawValue)
    if (ok && inline) setOpen(false)
    return ok
  }

  const pasteControls = operator ? (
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
              title={repoTargetLabel(target)}
              disabled={disabled}
              className="text-foreground hover:bg-muted/80 h-7 max-w-44 justify-start gap-1.5 rounded-md px-2 font-mono text-xs font-medium sm:max-w-60"
            />
          ) : (
            <Button
              type="button"
              variant="outline"
              role="combobox"
              aria-expanded={open}
              aria-labelledby="product-label"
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
      <PopoverContent align="start" className="w-80 max-w-[calc(100vw-2rem)] p-0">
        <Command>
          <CommandInput placeholder="Search products or GitHub repos…" />
          <CommandList className="max-h-72">
            {loading && (
              <div className="text-muted-foreground flex items-center gap-2 px-3 py-2 text-xs">
                <SpinnerGap className="size-3.5 animate-spin" aria-hidden />
                <span>Loading GitHub repositories…</span>
              </div>
            )}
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
                    onClick={() => void loadRepos()}
                    className="text-foreground shrink-0 font-medium hover:underline disabled:opacity-50"
                  >
                    Retry
                  </button>
                </div>
              </div>
            )}
            {fetchError && (
              <div className="bg-destructive/10 text-destructive mx-2 my-1.5 flex items-center justify-between gap-2 rounded-md border px-2.5 py-2 text-xs">
                <span>{fetchError}</span>
                <button
                  type="button"
                  disabled={loading}
                  onClick={() => void loadRepos()}
                  className="inline-flex items-center gap-1 font-medium underline disabled:opacity-50"
                >
                  <ArrowClockwise className="size-3" aria-hidden /> Retry
                </button>
              </div>
            )}
            {operator && loaded && !authNotice && !fetchError && (
              <div className="text-muted-foreground flex items-center justify-between border-b px-3 py-1 text-[0.6875rem]">
                <span>{repos.length} {repos.length === 1 ? "repository" : "repositories"}</span>
                <button
                  type="button"
                  disabled={loading}
                  onClick={() => void loadRepos()}
                  className="hover:text-foreground inline-flex items-center gap-1 disabled:opacity-50"
                >
                  <ArrowClockwise className="size-3" aria-hidden /> Refresh
                </button>
              </div>
            )}
            {!loading && !authNotice && !fetchError && <CommandEmpty>No matching project or repository.</CommandEmpty>}
            {(products.length > 0 || operator) && (
              <CommandGroup heading="Draft workspace">
                <CommandItem
                  value="new local draft project auto suggested name"
                  onSelect={() => {
                    onChange({ kind: "none" })
                    setPasteError(null)
                    setOpen(false)
                  }}
                >
                  <Check className={cn("size-3.5 shrink-0", target.kind === "none" ? "opacity-100" : "opacity-0")} aria-hidden />
                  <div className="min-w-0 flex-1">
                    <div className="truncate text-xs font-medium">New local draft project (auto)</div>
                    <div className="text-muted-foreground truncate text-[0.6875rem]">Start locally first and confirm GitHub repo name later</div>
                  </div>
                </CommandItem>
              </CommandGroup>
            )}
            {products.length > 0 && (
              <CommandGroup heading="Connected products">
                {products.map((p) => {
                  const repoSlug = productRepos?.[p]
                  const selected = target.kind === "product" && target.product === p
                  return (
                    <CommandItem
                      key={`prod:${p}`}
                      value={`product ${p} ${repoSlug ?? ""}`}
                      onSelect={() => {
                        onChange({ kind: "product", product: p, repo: repoSlug })
                        setPasteError(null)
                        setOpen(false)
                      }}
                    >
                      <Check className={cn("size-3.5 shrink-0", selected ? "opacity-100" : "opacity-0")} aria-hidden />
                      <div className="min-w-0 flex-1">
                        <div className="truncate font-mono text-xs font-medium">{p}</div>
                        {repoSlug && <div className="text-muted-foreground truncate font-mono text-[0.6875rem]">{repoSlug}</div>}
                      </div>
                    </CommandItem>
                  )
                })}
              </CommandGroup>
            )}
            {visibleGitHubRepos.length > 0 && (
              <CommandGroup heading="GitHub repositories">
                {visibleGitHubRepos.map((r) => {
                  const selected = target.kind === "repo" && target.repo.toLowerCase() === r.fullName.toLowerCase()
                  return (
                    <CommandItem
                      key={`repo:${r.fullName}`}
                      value={`repo ${r.fullName} ${r.description ?? ""} ${r.language ?? ""}`}
                      onSelect={() => {
                        onChange({ kind: "repo", repo: r.fullName, product: r.connectedProduct })
                        setPasteError(null)
                        setOpen(false)
                      }}
                    >
                      <Check className={cn("size-3.5 shrink-0", selected ? "opacity-100" : "opacity-0")} aria-hidden />
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-1.5">
                          <span className="truncate font-mono text-xs font-medium">{r.fullName}</span>
                          {r.private && <Lock className="text-muted-foreground size-3 shrink-0" aria-label="Private" />}
                          {r.language && (
                            <Badge variant="outline" className="px-1 py-0 text-[0.625rem]">
                              {r.language}
                            </Badge>
                          )}
                          {r.connectedProduct && (
                            <Badge variant="secondary" className="px-1 py-0 text-[0.625rem]">
                              connected
                            </Badge>
                          )}
                        </div>
                        {r.description && <p className="text-muted-foreground truncate text-[0.6875rem]">{r.description}</p>}
                      </div>
                    </CommandItem>
                  )
                })}
              </CommandGroup>
            )}
            {operator && (onCreateProject || onConnectProduct) && (
              <CommandGroup heading="Create or connect">
                {onCreateProject && (
                  <CommandItem
                    value="create new project initialize starter"
                    onSelect={() => {
                      setPasteError(null)
                      setOpen(false)
                      onCreateProject()
                    }}
                  >
                    <Plus className="size-3.5 shrink-0" aria-hidden />
                    <span>Create new project…</span>
                  </CommandItem>
                )}
                {onConnectProduct && (
                  <CommandItem
                    value="connect github repository existing product"
                    onSelect={() => {
                      setPasteError(null)
                      setOpen(false)
                      onConnectProduct()
                    }}
                  >
                    <GithubLogo className="size-3.5 shrink-0" aria-hidden />
                    <span>Connect GitHub repository…</span>
                  </CommandItem>
                )}
              </CommandGroup>
            )}
          </CommandList>
        </Command>
        {operator && (onCreateProject || onConnectProduct) && (
          <div className="bg-muted/20 flex items-center justify-between gap-2 border-t px-2.5 py-2">
            {onCreateProject && (
              <Button
                type="button"
                variant="outline"
                size="xs"
                className="flex-1 justify-center"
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
            {onConnectProduct && (
              <Button
                type="button"
                variant="ghost"
                size="xs"
                className={onCreateProject ? "shrink-0" : "flex-1 justify-center"}
                onClick={() => {
                  setPasteError(null)
                  setOpen(false)
                  onConnectProduct()
                }}
              >
                <GithubLogo className="size-3.5" aria-hidden />
                Connect repo
              </Button>
            )}
          </div>
        )}
        {inline && operator && (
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
          <Label id="product-label">On</Label>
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
            {target.product && <span className="text-muted-foreground">({target.product})</span>}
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
