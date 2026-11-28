import { lazy, useEffect, useState } from "react"
import { Link, Navigate, Route, Routes, useLocation, useParams, useSearchParams } from "react-router"

import { api } from "@/api/client"
import { AppShell } from "@/components/app-shell"
import { ErrorBoundary } from "@/components/error-boundary"
import { PageSkeleton } from "@/components/page"
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/optics/empty"
import { Button } from "@/components/optics/button"
import { LinkPage, SignInPage } from "@/pages/auth"
import { HomePage } from "@/pages/home"
import { requestPath, sectionPath, type TabSlug } from "@/lib/request-tabs"
import { useApp } from "@/lib/store"

const lazyPage = <K extends string>(load: () => Promise<Record<K, React.ComponentType>>, name: K) => lazy(() => load().then((m) => ({ default: m[name] })))

const AccessPageView = lazyPage(() => import("@/pages/access"), "AccessPageView")
const AcceptanceTab = lazyPage(() => import("@/pages/acceptance"), "AcceptanceTab")
const BugbashRoute = lazyPage(() => import("@/pages/bugbash"), "BugbashRoute")
const ConnectionsPageView = lazyPage(() => import("@/pages/setup"), "ConnectionsPageView")
const ConversationTab = lazyPage(() => import("@/pages/conversation"), "ConversationTab")
const ObserverPageView = lazyPage(() => import("@/pages/observer"), "ObserverPageView")
const OverviewTab = lazyPage(() => import("@/pages/overview"), "OverviewTab")
const OnboardingPage = lazyPage(() => import("@/pages/profile"), "OnboardingPage")
const PrefsPageView = lazyPage(() => import("@/pages/prefs"), "PrefsPageView")
const ProductPageView = lazyPage(() => import("@/pages/product"), "ProductPageView")
const ProfilePageView = lazyPage(() => import("@/pages/profile"), "ProfilePageView")
const ProgressTab = lazyPage(() => import("@/pages/progress"), "ProgressTab")
const ReleaseTab = lazyPage(() => import("@/pages/release"), "ReleaseTab")
const ReportTab = lazyPage(() => import("@/pages/report"), "ReportTab")
const ScorecardPageView = lazyPage(() => import("@/pages/scorecard"), "ScorecardPageView")
const SettingsTab = lazyPage(() => import("@/pages/settings"), "SettingsTab")
const TeamDetailPageView = lazyPage(() => import("@/pages/team"), "TeamDetailPageView")
const TeamsPageView = lazyPage(() => import("@/pages/team"), "TeamsPageView")
const UserSettingsPageView = lazyPage(() => import("@/pages/user-settings"), "UserSettingsPageView")

function Move({ slug, section, detailed = false }: { slug: TabSlug; section?: string; detailed?: boolean }) {
  const { id = "" } = useParams()
  const [params] = useSearchParams()
  const { hash } = useLocation()
  const view = detailed || params.get("view") === "detailed"
  const base = section ? sectionPath(id, slug, section, view) : requestPath(id, slug, view)
  return <Navigate replace to={`${base}${hash}`} />
}

function LegacyRequestRedirect() {
  const { id = "", "*": rest = "" } = useParams()
  const { search, hash } = useLocation()
  const path = rest ? `/c/${id}/${rest}` : `/c/${id}`
  return <Navigate replace to={`${path}${search}${hash}`} />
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
  const [failed, setFailed] = useState(false)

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
      () => {
        if (!ctl.signal.aborted) setFailed(true)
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
              <EmptyTitle>The factory could not be reached</EmptyTitle>
              <EmptyDescription>Check the connection and reload the page.</EmptyDescription>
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
          <Route path="access" element={<AccessPageView />} />
          <Route path="connections" element={<ConnectionsPageView />} />
          <Route path="observer" element={<ObserverPageView />} />
          <Route path="profile" element={<ProfilePageView />} />
          <Route path="settings" element={<UserSettingsPageView />} />
          <Route path="usage" element={<ScorecardPageView />} />
          <Route path="scorecard" element={<ScorecardPageView />} />
          <Route path="c/:id" element={<ConversationTab />} />
          <Route path="c/:id/overview" element={<OverviewTab />} />
          <Route path="c/:id/progress" element={<ProgressTab />} />
          <Route path="c/:id/conversation" element={<Move slug="" />} />
          <Route path="c/:id/report" element={<ReportTab />} />
          <Route path="c/:id/acceptance" element={<AcceptanceTab />} />
          <Route path="c/:id/release" element={<ReleaseTab />} />
          <Route path="c/:id/settings" element={<SettingsTab />} />
          <Route path="c/:id/bugbash" element={<BugbashRoute />} />
          <Route path="c/:id/decisions" element={<Move slug="report" section="decisions" />} />
          <Route path="c/:id/quality" element={<Move slug="report" section="quality" />} />
          <Route path="c/:id/trace" element={<Move slug="progress" detailed />} />
          <Route path="r/:id" element={<LegacyRequestRedirect />} />
          <Route path="r/:id/*" element={<LegacyRequestRedirect />} />
          <Route path="p/:product" element={<ProductPageView />} />
          <Route path="p/:product/preferences" element={<PrefsPageView />} />
          <Route path="teams" element={<TeamsPageView />} />
          <Route path="t/:team" element={<TeamDetailPageView />} />
          <Route path="p/:product/settings" element={<PrefsPageView />} />
          <Route path="*" element={<NotFound />} />
        </Route>
      </Routes>
    </ErrorBoundary>
  )
}
