import { WarningCircle } from "@phosphor-icons/react"
import { useCallback, useEffect, useState, type FormEvent, type ReactNode } from "react"
import { Navigate, useLocation, useNavigate, useParams } from "react-router"

import { api } from "@/api/client"
import type { AccessPage, TeamPage } from "@/api/types"
import { AskAccess } from "@/components/account/team/ask-access"
import { TeamHeader, TeamTabs, type TeamTab } from "@/components/account/team/header"
import { TeamOverview } from "@/components/account/team/overview"
import { TeamPeople } from "@/components/account/team/people"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { TeamActivity } from "@/components/person/team-activity"
import { TeamSetupPanel } from "@/components/team-setup-panel"
import { useTopBarViewSwitch } from "@/components/view-switch"
import { fetchHome } from "@/lib/home"
import { refreshProjects } from "@/lib/projects"
import { useApp } from "@/lib/store"
import { usePage } from "@/lib/use-page"

export function CreateTeamDialog({
  open,
  onOpenChange,
  onCreated,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  onCreated?: (slug: string) => void
}) {
  const [name, setName] = useState("")
  const [slug, setSlug] = useState("")
  const [description, setDescription] = useState("")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!name.trim()) {
      setError("Enter a team name.")
      return
    }
    setBusy(true)
    setError(null)
    try {
      const res = await api.post<{ notice?: string; team?: { slug: string } }>("/api/teams", {
        name: name.trim(),
        slug: slug.trim(),
        description: description.trim(),
      })
      toast.success(res.notice ?? "Created team.")
      setName("")
      setSlug("")
      setDescription("")
      onOpenChange(false)
      await Promise.all([fetchHome().catch(() => undefined), refreshProjects()])
      if (res.team?.slug) onCreated?.(res.team.slug)
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not create team.")
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogPopup containerClassName="max-w-md gap-4 pb-0">
        <form onSubmit={(e) => void submit(e)} className="grid gap-4">
          <DialogHeader>
            <DialogTitle>Create team</DialogTitle>
            <DialogDescription>A team keeps its projects and the people who work on them together. You become its owner.</DialogDescription>
          </DialogHeader>
          {error && (
            <Alert variant="destructive">
              <WarningCircle aria-hidden />
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}
          <div className="grid gap-1.5">
            <Label htmlFor="create-team-name">Team name</Label>
            <Input id="create-team-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="Core Platform" disabled={busy} required />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="create-team-slug">Team address (optional)</Label>
            <Input
              id="create-team-slug"
              value={slug}
              onChange={(e) => setSlug(e.target.value)}
              placeholder="core-platform"
              className="font-mono text-xs"
              disabled={busy}
            />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="create-team-desc">Description (optional)</Label>
            <Input
              id="create-team-desc"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="Customer storefront & internal APIs"
              disabled={busy}
            />
          </div>
          <DialogFooter>
            <DialogClose render={<Button type="button" variant="outline" disabled={busy} />}>Cancel</DialogClose>
            <Button type="submit" disabled={busy}>
              {busy ? "Creating…" : "Create team"}
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  )
}

function CurrentTeamRedirect({ suffix }: { suffix: string }) {
  const home = useApp((s) => s.home)
  const activeTeam = useApp((s) => s.activeTeam)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    if (!home) fetchHome().catch(() => setFailed(true))
  }, [home])

  if (failed) return <Navigate to="/" replace />
  if (!home) return <PageSkeleton rows={2} />
  const teams = home.teams ?? []
  const slug = teams.find((t) => t.slug === activeTeam)?.slug ?? teams[0]?.slug
  return <Navigate replace to={slug ? `/t/${encodeURIComponent(slug)}${suffix}` : "/welcome/team"} />
}

export function TeamsRedirect() {
  return <CurrentTeamRedirect suffix="" />
}

export function AccessRedirect() {
  return <CurrentTeamRedirect suffix="/people" />
}

export function TeamSetupPageView() {
  const navigate = useNavigate()
  const home = useApp((s) => s.home)
  const setActiveTeam = useApp((s) => s.setActiveTeam)
  const [started, setStarted] = useState(false)

  useEffect(() => {
    if (!home) void fetchHome().catch(() => undefined)
  }, [home])

  if (!home) return <PageSkeleton rows={2} />
  if (!started && (home.teams?.length ?? 0) > 0) return <Navigate to="/" replace />

  return (
    <PageBody>
      <div className="mx-auto max-w-xl pt-4 md:pt-[8vh]">
        <TeamSetupPanel
          onCreated={() => setStarted(true)}
          onDone={(slug) => {
            if (slug) setActiveTeam(slug)
            navigate(slug ? `/t/${encodeURIComponent(slug)}/people` : "/", { replace: true })
          }}
        />
      </div>
    </PageBody>
  )
}

export function TeamDetailPageView() {
  const { team = "" } = useParams()
  const { pathname } = useLocation()
  const tab: TeamTab = pathname.replace(/\/+$/, "").endsWith("/people") ? "people" : "overview"
  useTopBarViewSwitch(tab === "overview")
  const page = usePage<TeamPage>(`/api/t/${encodeURIComponent(team)}`, 8000)
  const isOperator = useApp((s) => (s.session?.signedIn ? s.session.operator : false))
  const refetch = page.refetch

  const syncAfterMutation = useCallback(async () => {
    await Promise.all([fetchHome().catch(() => undefined), refreshProjects()])
    refetch()
  }, [refetch])

  if (page.error?.status === 404 && !page.data) {
    return (
      <PageBody narrow>
        <AskAccess slug={team} onJoined={refetch} />
      </PageBody>
    )
  }

  return (
    <PageBody>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => (
          <>
            <TeamHeader key={d.slug} d={d} syncAfterMutation={syncAfterMutation} />
            {tab === "overview" && <TeamActivity slug={d.slug} name={d.name} />}
            <TeamTabs slug={d.slug} active={tab} />
            {tab === "overview" ? (
              <TeamOverview key={d.slug} d={d} syncAfterMutation={syncAfterMutation} />
            ) : isOperator ? (
              <OperatorAccess>{(access) => <TeamPeople d={d} access={access} syncAfterMutation={syncAfterMutation} />}</OperatorAccess>
            ) : (
              <TeamPeople d={d} access={null} syncAfterMutation={syncAfterMutation} />
            )}
          </>
        )}
      </Loaded>
    </PageBody>
  )
}

function OperatorAccess({ children }: { children: (access: { data: AccessPage | null; refetch: () => void }) => ReactNode }) {
  const access = usePage<AccessPage>("/api/access", 10000)
  return <>{children({ data: access.data, refetch: access.refetch })}</>
}
