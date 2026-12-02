import { lazy, useEffect, useState } from "react"
import { Link, Navigate, Route, Routes, useLocation, useParams, useSearchParams } from "react-router"

import { ApiError, api } from "@/api/client"
import { AppShell } from "@/components/app-shell"
import { ErrorBoundary } from "@/components/error-boundary"
import { PageSkeleton } from "@/components/page"
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/optics/empty"
import { Button } from "@/components/optics/button"
import { LinkPage, SignInPage } from "@/pages/auth"
import { HomePage } from "@/pages/home"
import { sectionPath, type TabSlug } from "@/lib/request-tabs"
import { useApp } from "@/lib/store"

const lazyPage = <K extends string>(load: () => Promise<Record<K, React.ComponentType>>, name: K) => lazy(() => load().then((m) => ({ default: m[name] })))

const DecisionsTab = lazyPage(() => import("@/pages/decisions"), "DecisionsTab")
const BugbashRoute = lazyPage(() => import("@/pages/bugbash"), "BugbashRoute")
const ConnectionsPageView = lazyPage(() => import("@/pages/setup"), "ConnectionsPageView")
const ConversationTab = lazyPage(() => import("@/pages/conversation"), "ConversationTab")
const ObserverPageView = lazyPage(() => import("@/pages/observer"), "ObserverPageView")
const OverviewTab = lazyPage(() => import("@/pages/overview"), "OverviewTab")
const OnboardingPage = lazyPage(() => import("@/pages/profile"), "OnboardingPage")
const ProjectsPageView = lazyPage(() => import("@/pages/projects"), "ProjectsPageView")
const ProjectOverviewPage = lazyPage(() => import("@/pages/project/overview"), "ProjectOverviewPage")
const ProjectDeploymentsPage = lazyPage(() => import("@/pages/project/deployments"), "ProjectDeploymentsPage")
const ProjectCIPage = lazyPage(() => import("@/pages/project/ci"), "ProjectCIPage")
const ProjectBoardPage = lazyPage(() => import("@/pages/project/board"), "ProjectBoardPage")
const ProjectLogsPage = lazyPage(() => import("@/pages/project/logs"), "ProjectLogsPage")
const ProjectAnalyticsPage = lazyPage(() => import("@/pages/project/analytics"), "ProjectAnalyticsPage")
const ProjectEnvPage = lazyPage(() => import("@/pages/project/env"), "ProjectEnvPage")
const ProjectStoragePage = lazyPage(() => import("@/pages/project/storage"), "ProjectStoragePage")
const ProjectUsagePage = lazyPage(() => import("@/pages/project/usage"), "ProjectUsagePage")
const ProjectSettingsPage = lazyPage(() => import("@/pages/project/settings"), "ProjectSettingsPage")
const ProfilePageView = lazyPage(() => import("@/pages/profile"), "ProfilePageView")
const QuestionsTab = lazyPage(() => import("@/pages/evidence"), "QuestionsTab")
const PlanTab = lazyPage(() => import("@/pages/evidence"), "PlanTab")
const FactoryTab = lazyPage(() => import("@/pages/evidence"), "FactoryTab")
const LogsTab = lazyPage(() => import("@/pages/evidence"), "LogsTab")
const SignoffTab = lazyPage(() => import("@/pages/release"), "SignoffTab")
const ScorecardPageView = lazyPage(() => import("@/pages/scorecard"), "ScorecardPageView")
const FeedbackPageView = lazyPage(() => import("@/pages/feedback"), "FeedbackPageView")
const SettingsTab = lazyPage(() => import("@/pages/settings"), "SettingsTab")
const TeamDetailPageView = lazyPage(() => import("@/pages/team"), "TeamDetailPageView")
const TeamsRedirect = lazyPage(() => import("@/pages/team"), "TeamsRedirect")
const AccessRedirect = lazyPage(() => import("@/pages/team"), "AccessRedirect")
const TeamSetupPageView = lazyPage(() => import("@/pages/team"), "TeamSetupPageView")
const PersonPageView = lazyPage(() => import("@/pages/person"), "PersonPageView")
const UserSettingsPageView = lazyPage(() => import("@/pages/user-settings"), "UserSettingsPageView")

function Move({ slug }: { slug: TabSlug }) {
  const { id = "" } = useParams()
  const [params] = useSearchParams()
  const { hash } = useLocation()
  const to = sectionPath(id, slug, params.get("section") ?? "", params.get("view") === "detailed")
  return <Navigate replace to={to.includes("#") ? to : `${to}${hash}`} />
}

function LegacyRequestRedirect() {
  const { id = "", "*": rest = "" } = useParams()
  const { search, hash } = useLocation()
  const path = rest ? `/c/${id}/${rest}` : `/c/${id}`
  return <Navigate replace to={`${path}${search}${hash}`} />
}

const oldSettingsSection: Record<string, string> = { general: "general", about: "general", preferences: "preferences", settings: "preferences", access: "access", danger: "danger" }

function ProjectSettingsRedirect({ section }: { section?: string }) {
  const { project = "" } = useParams()
  const [params] = useSearchParams()
  const { hash } = useLocation()
  const to = section ?? oldSettingsSection[params.get("tab") ?? hash.slice(1)] ?? "general"
  const view = params.get("view") === "detailed" ? "?view=detailed" : ""
  return <Navigate replace to={`/p/${encodeURIComponent(project)}/settings/${to}${view}`} />
}

function NotFound() {
  return (
    <Empty className="border">
      <EmptyHeader>
        <EmptyTitle>Page not found</EmptyTitle>
        <EmptyDescription>There is nothing at this address.</EmptyDescription>
      </EmptyHeader>
      <EmptyContent>
        <Button render={<Link to="/" />} variant="outline">
          Back to conversations
        </Button>
      </EmptyContent>
    </Empty>
  )
}

function Protected() {
  const session = useApp((s) => s.session)
  if (!session?.signedIn) return <Navigate to="/signin" replace />
  if (session.needsOnboarding) return <Navigate to="/onboarding" replace />
  return <AppShell user={session} />
}

function ProtectedOnboarding() {
  const session = useApp((s) => s.session)
  if (!session?.signedIn) return <Navigate to="/signin" replace />
  return <OnboardingPage />
}

export function App() {
  const session = useApp((s) => s.session)
  const setSession = useApp((s) => s.setSession)
  const [failed, setFailed] = useState<{ reason: string } | null>(null)

  useEffect(() => {
    const ctl = new AbortController()
    api.session(ctl.signal).then(
      async (s) => {
        if (!s.signedIn && s.tailscaleAutoSignIn) {
          try {
            await api.post("/api/signin/tailscale")
            const next = await api.session(ctl.signal)
            if (!ctl.signal.aborted) setSession(next)
            return
          } catch {
            if (ctl.signal.aborted) return
          }
        }
        if (!ctl.signal.aborted) setSession(s)
      },
      (err: unknown) => {
        if (!ctl.signal.aborted) setFailed({ reason: err instanceof ApiError && err.status >= 500 ? err.message : "" })
      },
    )
    return () => ctl.abort()
  }, [setSession])

  if (!session) {
    return (
      <div className="grid min-h-screen w-full place-items-center p-6 supports-[height:100dvh]:min-h-dvh [&>*]:w-full [&>*]:max-w-md">
        {failed ? (
          <Empty className="border">
            <EmptyHeader>
              <EmptyTitle>{failed.reason ? "The factory is up but cannot work right now" : "The factory could not be reached"}</EmptyTitle>
              <EmptyDescription>{failed.reason ? `${failed.reason[0]?.toUpperCase()}${failed.reason.slice(1)}.` : "Check the connection and reload the page."}</EmptyDescription>
            </EmptyHeader>
            <EmptyContent>
              <Button variant="outline" onClick={() => location.reload()}>
                Reload
              </Button>
            </EmptyContent>
          </Empty>
        ) : (
          <PageSkeleton />
        )}
      </div>
    )
  }

  return (
    <ErrorBoundary>
      <Routes>
        <Route path="/signin" element={<SignInPage />} />
        <Route path="/link" element={<LinkPage />} />
        <Route path="/onboarding" element={<ProtectedOnboarding />} />
        <Route element={<Protected />}>
          <Route index element={<HomePage />} />
          <Route path="projects" element={<ProjectsPageView />} />
          <Route path="access" element={<AccessRedirect />} />
          <Route path="connections" element={<ConnectionsPageView />} />
          <Route path="observer" element={<ObserverPageView />} />
          <Route path="profile" element={<ProfilePageView />} />
          <Route path="settings" element={<UserSettingsPageView />} />
          <Route path="usage" element={<ScorecardPageView />} />
          <Route path="scorecard" element={<ScorecardPageView />} />
          <Route path="feedback" element={<FeedbackPageView />} />
          <Route path="c/:id" element={<ConversationTab />} />
          <Route path="c/:id/overview" element={<OverviewTab />} />
          <Route path="c/:id/evidence" element={<Move slug="evidence" />} />
          <Route path="c/:id/evidence/questions" element={<QuestionsTab />} />
          <Route path="c/:id/evidence/decisions" element={<DecisionsTab />} />
          <Route path="c/:id/evidence/plan" element={<PlanTab />} />
          <Route path="c/:id/evidence/factory" element={<FactoryTab />} />
          <Route path="c/:id/evidence/logs" element={<LogsTab />} />
          <Route path="c/:id/signoff" element={<SignoffTab />} />
          <Route path="c/:id/settings" element={<Move slug="settings" />} />
          <Route path="c/:id/settings/:section" element={<SettingsTab />} />
          <Route path="c/:id/bugbash" element={<BugbashRoute />} />
          <Route path="c/:id/conversation" element={<Move slug="conversation" />} />
          <Route path="c/:id/progress" element={<Move slug="progress" />} />
          <Route path="c/:id/report" element={<Move slug="report" />} />
          <Route path="c/:id/acceptance" element={<Move slug="acceptance" />} />
          <Route path="c/:id/release" element={<Move slug="release" />} />
          <Route path="c/:id/decisions" element={<Move slug="decisions" />} />
          <Route path="c/:id/quality" element={<Move slug="quality" />} />
          <Route path="c/:id/trace" element={<Move slug="trace" />} />
          <Route path="r/:id" element={<LegacyRequestRedirect />} />
          <Route path="r/:id/*" element={<LegacyRequestRedirect />} />
          <Route path="p/:project" element={<ProjectOverviewPage />} />
          <Route path="p/:project/deployments" element={<ProjectDeploymentsPage />} />
          <Route path="p/:project/ci" element={<ProjectCIPage />} />
          <Route path="p/:project/logs" element={<ProjectLogsPage />} />
          <Route path="p/:project/board" element={<ProjectBoardPage />} />
          <Route path="p/:project/analytics" element={<ProjectAnalyticsPage />} />
          <Route path="p/:project/env" element={<ProjectEnvPage />} />
          <Route path="p/:project/storage" element={<ProjectStoragePage />} />
          <Route path="p/:project/usage" element={<ProjectUsagePage />} />
          <Route path="p/:project/preferences" element={<ProjectSettingsRedirect section="preferences" />} />
          <Route path="teams" element={<TeamsRedirect />} />
          <Route path="welcome/team" element={<TeamSetupPageView />} />
          <Route path="t/:team" element={<TeamDetailPageView />} />
          <Route path="u/:handle" element={<PersonPageView />} />
          <Route path="t/:team/people" element={<TeamDetailPageView />} />
          <Route path="p/:project/settings" element={<ProjectSettingsRedirect />} />
          <Route path="p/:project/settings/:section" element={<ProjectSettingsPage />} />
          <Route path="*" element={<NotFound />} />
        </Route>
      </Routes>
    </ErrorBoundary>
  )
}
