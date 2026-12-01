import { ArrowClockwise, Check, FolderPlus, GithubLogo, Lock, MagnifyingGlass, SpinnerGap, WarningCircle } from "@phosphor-icons/react"
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent, type RefObject } from "react"
import { Link } from "react-router"

import { api } from "@/api/client"
import type { CreateProjectResponse, GitHubRepo, GitHubReposResponse } from "@/api/types"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { ConnectGate, useCan } from "@/components/connect-gate"
import { Button } from "@/components/optics/button"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { toast } from "@/components/optics/sonner"
import { readCache, writeCache } from "@/lib/cache"
import { parseGitHubRepoRef } from "@/lib/github-repo"
import { refreshProjects } from "@/lib/projects"
import { useApp } from "@/lib/store"
import { cn } from "@/lib/utils"

type ConnectMode = "github" | "init"

const initTypeOptions = [
  { value: "web-app", label: "Web application (React + Vite)" },
  { value: "web-blog", label: "Web blog (React + Vite)" },
]

const connectTypeOptions = [
  { value: "auto", label: "Auto-detect stack from repository" },
  ...initTypeOptions,
]

function ConnectProjectDialogForm({
  onClose,
  inFlightRef,
  connectedProjects,
  onCreated,
  initialMode = "github",
  defaultTeam,
}: {
  onClose: () => void
  inFlightRef: RefObject<boolean>
  connectedProjects: string[]
  onCreated?: (projectName: string) => void
  initialMode?: ConnectMode
  defaultTeam?: string
}) {
  const teamsRaw = useApp((s) => s.home?.teams)
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const teams = useMemo(() => (teamsRaw ?? []).filter((t) => operator || t.role === "owner" || t.role === "member"), [teamsRaw, operator])
  const [chosenTeam, setChosenTeam] = useState(defaultTeam ?? "")
  /** Every project belongs to a team: the one asked for, else the first they build in. With none, the server makes them a personal team. */
  const selectedTeam = teams.some((t) => t.slug === chosenTeam) ? chosenTeam : (teams[0]?.slug ?? "")
  const [mode, setMode] = useState<ConnectMode>(initialMode)
  const [repoInput, setRepoInput] = useState("")
  const [repoSearch, setRepoSearch] = useState("")
  const [customSlug, setCustomSlug] = useState("")
  const [initSlug, setInitSlug] = useState("")
  const [initType, setInitType] = useState("web-app")
  const [connectType, setConnectType] = useState("auto")
  const initialReposCache = readCache<GitHubReposResponse>("/api/github/repos")
  const [repos, setRepos] = useState<GitHubRepo[]>(() => (initialReposCache?.authenticated ? (initialReposCache.repos ?? []) : []))
  const [authNotice, setAuthNotice] = useState<string | null>(() =>
    initialReposCache && !initialReposCache.authenticated ? initialReposCache.error || "Sign in to GitHub in Connections to browse your repositories." : null,
  )
  const [fetchError, setFetchError] = useState<string | null>(null)
  const [loadingRepos, setLoadingRepos] = useState(() => initialReposCache === null)
  const can = useCan().createProject
  const [submitting, setSubmitting] = useState(false)
  const [submitError, setSubmitError] = useState<string | null>(null)
  const abortRef = useRef<AbortController | null>(null)
  const reqSeq = useRef(0)

  const applyReposResponse = useCallback((res: GitHubReposResponse) => {
    writeCache("/api/github/repos", res)
    if (!res.authenticated) {
      setRepos([])
      setFetchError(null)
      setAuthNotice(res.error || "Sign in to GitHub in Connections to browse your repositories.")
    } else {
      setAuthNotice(null)
      setFetchError(null)
      setRepos(res.repos ?? [])
    }
  }, [])

  const applyReposError = useCallback((err: unknown) => {
    setRepos([])
    setAuthNotice(null)
    setFetchError(err instanceof Error ? err.message : "Could not load GitHub repositories.")
  }, [])

  const loadRepos = useCallback(async () => {
    abortRef.current?.abort()
    const ctl = new AbortController()
    abortRef.current = ctl
    const seq = ++reqSeq.current
    setLoadingRepos(true)
    setAuthNotice(null)
    setFetchError(null)
    try {
      const res = await api.get<GitHubReposResponse>("/api/github/repos", ctl.signal)
      if (seq !== reqSeq.current) return
      applyReposResponse(res)
    } catch (err) {
      if (err instanceof DOMException && err.name === "AbortError") return
      if (seq !== reqSeq.current) return
      applyReposError(err)
    } finally {
      if (seq === reqSeq.current) {
        setLoadingRepos(false)
      }
    }
  }, [applyReposError, applyReposResponse])

  useEffect(() => {
    const ctl = new AbortController()
    abortRef.current = ctl
    const seq = ++reqSeq.current
    api.get<GitHubReposResponse>("/api/github/repos", ctl.signal).then(
      (res) => {
        if (ctl.signal.aborted || seq !== reqSeq.current) return
        applyReposResponse(res)
        setLoadingRepos(false)
      },
      (err: unknown) => {
        if (ctl.signal.aborted || seq !== reqSeq.current) return
        applyReposError(err)
        setLoadingRepos(false)
      },
    )
    return () => {
      ctl.abort()
    }
  }, [applyReposError, applyReposResponse])

  const switchMode = (next: ConnectMode) => {
    setMode(next)
    setSubmitError(null)
    if (next === "github") {
      void loadRepos()
    }
  }

  const connectedSet = new Set(connectedProjects)
  const q = repoSearch.trim().toLowerCase()
  const availableRepos = repos.filter((r) => {
    if (r.connectedProject && connectedSet.has(r.connectedProject)) return false
    if (!q) return true
    return `${r.fullName} ${r.description ?? ""} ${r.language ?? ""}`.toLowerCase().includes(q)
  })

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (inFlightRef.current) return
    setSubmitError(null)

    const fields: Record<string, string> = {}
    if (mode === "github") {
      const trimmedRepo = repoInput.trim()
      if (!trimmedRepo) {
        setSubmitError("Select a GitHub repository or enter owner/repo.")
        return
      }
      try {
        fields.repo = parseGitHubRepoRef(trimmedRepo).slug
      } catch (err) {
        setSubmitError(err instanceof Error ? err.message : "Enter a valid GitHub repository.")
        return
      }
      if (customSlug.trim()) fields.name = customSlug.trim()
      if (connectType !== "auto") fields.type = connectType
    } else {
      const slug = initSlug.trim()
      if (!slug) {
        setSubmitError("Enter a project name using lowercase letters, digits, and dashes.")
        return
      }
      fields.name = slug
      fields.type = initType
    }
    if (selectedTeam.trim()) {
      fields.team = selectedTeam.trim()
    }

    inFlightRef.current = true
    setSubmitting(true)
    try {
      const res = await api.post<CreateProjectResponse>("/api/projects", fields)
      await refreshProjects()
      toast.success(
        res.project.created
          ? `Initialized repository for ${res.project.name}.`
          : `Connected project ${res.project.name}.`,
      )
      onClose()
      onCreated?.(res.project.name)
    } catch (err) {
      setSubmitError(err instanceof Error ? err.message : "Could not set up the project repository.")
    } finally {
      inFlightRef.current = false
      setSubmitting(false)
    }
  }

  return (
    <form onSubmit={(e) => void submit(e)} className="grid gap-4">
      <DialogHeader>
        <DialogTitle>Add project</DialogTitle>
        <DialogDescription>Every project is backed by a Git repository. Connect an existing GitHub repository or initialize a new starter repository.</DialogDescription>
      </DialogHeader>

      <div role="tablist" aria-label="Project source" className="bg-muted/60 grid grid-cols-2 gap-1 rounded-lg border p-1">
        <button
          type="button"
          role="tab"
          aria-selected={mode === "github"}
          disabled={submitting}
          onClick={() => switchMode("github")}
          className={cn(
            "flex items-center justify-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring/50",
            mode === "github" ? "bg-background text-foreground shadow-xs" : "text-muted-foreground hover:text-foreground",
          )}
        >
          <GithubLogo className="size-3.5 shrink-0" aria-hidden />
          <span>Connect GitHub repo</span>
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={mode === "init"}
          disabled={submitting}
          onClick={() => switchMode("init")}
          className={cn(
            "flex items-center justify-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring/50",
            mode === "init" ? "bg-background text-foreground shadow-xs" : "text-muted-foreground hover:text-foreground",
          )}
        >
          <FolderPlus className="size-3.5 shrink-0" aria-hidden />
          <span>Create new project</span>
        </button>
      </div>

      {submitError && (
        <Alert variant="destructive">
          <WarningCircle aria-hidden />
          <AlertDescription>{submitError}</AlertDescription>
        </Alert>
      )}

      {mode === "github" ? (
        <div className="grid gap-3">
          <div className="grid gap-1.5">
            <Label htmlFor="connect-repo-ref">GitHub repository</Label>
            <Input
              id="connect-repo-ref"
              value={repoInput}
              disabled={submitting}
              onChange={(e) => {
                setRepoInput(e.target.value)
                setSubmitError(null)
              }}
              placeholder="owner/repo or https://github.com/owner/repo"
              autoComplete="off"
              className="font-mono text-xs"
            />
          </div>

          {loadingRepos && (
            <div className="text-muted-foreground flex items-center gap-2 rounded-lg border px-3 py-2 text-xs">
              <SpinnerGap className="size-3.5 animate-spin" aria-hidden />
              <span>Loading GitHub repositories…</span>
            </div>
          )}

          {authNotice && (
            <div className="bg-muted/50 text-muted-foreground flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs">
              <span>{authNotice}</span>
              <div className="flex items-center gap-2">
                <Link
                  to="/connections"
                  onClick={onClose}
                  className="text-foreground font-medium underline underline-offset-2"
                >
                  Connect GitHub
                </Link>
                <button
                  type="button"
                  disabled={loadingRepos}
                  onClick={() => void loadRepos()}
                  className="text-foreground font-medium underline-offset-2 hover:underline"
                >
                  Retry
                </button>
              </div>
            </div>
          )}

          {fetchError && (
            <div className="bg-danger/10 text-danger flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs">
              <span>{fetchError}</span>
              <button
                type="button"
                disabled={loadingRepos}
                onClick={() => void loadRepos()}
                className="inline-flex items-center gap-1 font-medium underline"
              >
                <ArrowClockwise className="size-3" aria-hidden /> Retry
              </button>
            </div>
          )}

          {!loadingRepos && !authNotice && !fetchError && repos.length > 0 && (
            <div className="grid gap-1.5">
              <div className="flex items-center justify-between gap-2">
                <div className="relative flex-1">
                  <MagnifyingGlass aria-hidden className="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2" />
                  <Input
                    aria-label="Filter repositories"
                    value={repoSearch}
                    onChange={(e) => setRepoSearch(e.target.value)}
                    placeholder="Filter your repositories…"
                    className="h-8 pl-8 text-xs"
                  />
                </div>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  disabled={loadingRepos}
                  onClick={() => void loadRepos()}
                >
                  <ArrowClockwise className="size-3.5" aria-hidden /> Refresh
                </Button>
              </div>
              <div className="max-h-44 overflow-y-auto rounded-lg border divide-y">
                {availableRepos.length === 0 ? (
                  <p className="text-muted-foreground px-3 py-4 text-center text-xs">No unconnected matching repositories.</p>
                ) : (
                  availableRepos.map((r) => {
                    const selected = repoInput.trim().toLowerCase() === r.fullName.toLowerCase()
                    return (
                      <button
                        key={r.fullName}
                        type="button"
                        disabled={submitting}
                        onClick={() => {
                          setRepoInput(r.fullName)
                          setSubmitError(null)
                        }}
                        className={cn(
                          "hover:bg-muted/60 flex w-full items-start gap-2 px-3 py-2 text-left transition-colors",
                          selected && "bg-muted",
                        )}
                      >
                        <Check className={cn("mt-0.5 size-3.5 shrink-0", selected ? "opacity-100" : "opacity-0")} aria-hidden />
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center gap-1.5">
                            <span className="truncate font-mono text-xs font-medium">{r.fullName}</span>
                            {r.private && <Lock className="text-muted-foreground size-3 shrink-0" aria-label="Private" />}
                            {r.language && <Badge variant="outline" className="px-1 py-0 text-xs">{r.language}</Badge>}
                          </div>
                          {r.description && <p className="text-muted-foreground truncate text-xs">{r.description}</p>}
                        </div>
                      </button>
                    )
                  })
                )}
              </div>
            </div>
          )}

          <div className="grid gap-3 sm:grid-cols-2">
            <div className="grid gap-1.5">
              <Label htmlFor="connect-repo-slug">Project name (optional)</Label>
              <Input
                id="connect-repo-slug"
                value={customSlug}
                disabled={submitting}
                onChange={(e) => setCustomSlug(e.target.value)}
                placeholder="Auto from repository"
                autoComplete="off"
                className="font-mono text-xs"
              />
            </div>
            <div className="grid gap-1.5">
              <Label id="connect-repo-type-label">Project type</Label>
              <Select value={connectType} onValueChange={(v) => setConnectType(String(v))} items={connectTypeOptions}>
                <SelectTrigger aria-labelledby="connect-repo-type-label" className="w-full text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {connectTypeOptions.map((o) => (
                    <SelectItem key={o.value} value={o.value}>
                      {o.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>
        </div>
      ) : (
        <div className="grid gap-3">
          <div className="grid gap-1.5">
            <Label htmlFor="init-project-slug">Project name</Label>
            <Input
              id="init-project-slug"
              value={initSlug}
              disabled={submitting}
              onChange={(e) => {
                setInitSlug(e.target.value)
                setSubmitError(null)
              }}
              placeholder="bakery-blog"
              autoComplete="off"
              className="font-mono text-xs"
            />
            <p className="text-muted-foreground text-xs">Lowercase letters, digits, and dashes. Creates a new Git repository with main and staging branches.</p>
          </div>
          <div className="grid gap-1.5">
            <Label id="init-project-type-label">Starter template</Label>
            <Select value={initType} onValueChange={(v) => setInitType(String(v))} items={initTypeOptions}>
              <SelectTrigger aria-labelledby="init-project-type-label" className="w-full text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {initTypeOptions.map((o) => (
                  <SelectItem key={o.value} value={o.value}>
                    {o.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>
      )}

      {teams.length > 0 && (
        <div className="grid gap-1.5">
          <Label id="connect-team-label">Team</Label>
          <Select value={selectedTeam} onValueChange={(v) => setChosenTeam(String(v ?? ""))}>
            <SelectTrigger aria-labelledby="connect-team-label" className="w-full text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {teams.map((t) => (
                <SelectItem key={t.slug} value={t.slug}>
                  {t.name} ({t.slug})
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      )}

      {!can.allowed && <ConnectGate reason={can.reason ?? "Connect GitHub under Your connections to create the project."} action="Connect GitHub" />}
      <DialogFooter>
        <DialogClose render={<Button type="button" variant="outline" disabled={submitting} />}>Cancel</DialogClose>
        <Button type="submit" disabled={submitting || !can.allowed} aria-busy={submitting}>
          {submitting ? (
            <>
              <SpinnerGap className="size-4 animate-spin" aria-hidden />
              {mode === "github" ? "Connecting…" : "Creating…"}
            </>
          ) : mode === "github" ? (
            "Connect repository"
          ) : (
            "Create repository"
          )}
        </Button>
      </DialogFooter>
    </form>
  )
}

export function ConnectProjectDialog({
  open,
  onOpenChange,
  connectedProjects,
  onCreated,
  initialMode = "github",
  defaultTeam,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  connectedProjects: string[]
  onCreated?: (projectName: string) => void
  initialMode?: ConnectMode
  defaultTeam?: string
}) {
  const inFlightRef = useRef(false)
  return (
    <Dialog open={open} onOpenChange={(next) => { if (!inFlightRef.current) onOpenChange(next) }}>
      <DialogPopup containerClassName="max-w-xl gap-5 pb-0">
        {open && (
          <ConnectProjectDialogForm
            onClose={() => onOpenChange(false)}
            inFlightRef={inFlightRef}
            connectedProjects={connectedProjects}
            onCreated={onCreated}
            initialMode={initialMode}
            defaultTeam={defaultTeam}
          />
        )}
      </DialogPopup>
    </Dialog>
  )
}
