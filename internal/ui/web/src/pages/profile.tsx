import { ArrowRight, Check } from "@phosphor-icons/react"
import { useState } from "react"
import { Link, useNavigate } from "react-router"

import { api } from "@/api/client"
import { ThemeSwitch } from "@/components/app-shell"
import { Brand } from "@/components/brand"
import { LearnedFromAnswers } from "@/components/observer-profile/learned"
import { ProfileForm } from "@/components/observer-profile/profile-form"
import { StepsTrack } from "@/components/onboarding/steps-track"
import { Button } from "@/components/optics/button"
import { Toaster, toast } from "@/components/optics/sonner"
import { PageBody, PageHeader } from "@/components/page"
import { TeamSetupPanel } from "@/components/team-setup-panel"
import { fetchHome } from "@/lib/home"
import { useApp } from "@/lib/store"
import { ConnectionsPanel } from "@/pages/setup"

/** The Observer profile editor: the few answers, then what the Observer learned from the person's own answers. */
export function ProfileWizard({
  mode,
  onComplete,
  skipping = false,
  backToConnections,
}: {
  mode: "onboarding" | "settings"
  onComplete?: () => void
  skipping?: boolean
  backToConnections?: () => void
}) {
  return (
    <ProfileForm mode={mode} onSaved={onComplete} skipping={skipping} onBack={backToConnections}>
      {mode === "settings" ? (
        <LearnedFromAnswers />
      ) : (
        <p className="text-muted-foreground text-sm text-pretty">
          The Observer also learns from the answers you give in your conversations. You confirm what it learned in your Observer profile.
        </p>
      )}
    </ProfileForm>
  )
}

export function OnboardingPage() {
  const navigate = useNavigate()
  const setSession = useApp((s) => s.setSession)
  const setActiveTeam = useApp((s) => s.setActiveTeam)
  const [activePhase, setPhase] = useState<"connections" | "profile" | "team">("connections")
  const [skipping, setSkipping] = useState(false)

  const goToTeamStep = async () => {
    const home = await fetchHome().catch(() => null)
    if (home && (home.teams?.length ?? 0) === 0) setPhase("team")
    else navigate("/", { replace: true })
  }

  const completeOnboarding = async (toastMsg: string) => {
    setSkipping(true)
    try {
      await api.post("/api/account/onboarding/skip")
      setSession(await api.session())
      toast.success(toastMsg)
      await goToTeamStep()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not finish onboarding.")
    } finally {
      setSkipping(false)
    }
  }

  return (
    <div className="bg-background flex min-h-screen w-full flex-col supports-[height:100dvh]:min-h-dvh">
      <header className="flex items-center justify-between gap-4 px-4 py-3 sm:px-8">
        <Brand />
        <div className="flex items-center gap-2">
          {activePhase !== "team" && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              disabled={skipping}
              onClick={() => void completeOnboarding("Skipped for now. Complete setup anytime from Connections or Observer profile.")}
            >
              Skip for now
            </Button>
          )}
          <ThemeSwitch />
        </div>
      </header>
      <div className="turbo-plum-divider" aria-hidden />
      <main id="main" className="mx-auto w-full max-w-4xl flex-1 px-4 py-6 sm:px-6 sm:py-10">
        <div className="mb-8 space-y-2">
          <h1 className="text-3xl leading-[1.1] font-semibold sm:text-4xl">
            {activePhase === "team" ? "Set up your team" : activePhase === "connections" ? "Connect your tools" : "Your preferences"}
          </h1>
          <p className="text-muted-foreground text-sm text-pretty">
            {activePhase === "team"
              ? "Your account is ready. A team keeps your projects and the people who work on them together. Skip it and set one up later from the team switcher."
              : activePhase === "connections"
                ? "Runs need at least one agent connection. Connect your own GitHub and an agent now, or skip this and do it later from Your connections."
                : "Every question is optional, and you can change your answers any time in your Observer profile."}
          </p>
        </div>
        {activePhase === "connections" && (
          <div className="mb-8">
            <StepsTrack
              label="Sign-up setup steps"
              steps={[
                { id: "connections", title: "Connect your tools" },
                { id: "profile", title: "Your preferences" },
              ]}
              current={0}
              onSelect={(i) => setPhase(i === 0 ? "connections" : "profile")}
            />
          </div>
        )}
        {activePhase === "team" ? (
          <TeamSetupPanel
            onDone={(slug) => {
              if (slug) setActiveTeam(slug)
              navigate(slug ? `/t/${encodeURIComponent(slug)}/people` : "/", { replace: true })
            }}
          />
        ) : activePhase === "connections" ? (
          <div className="space-y-5">
            <ConnectionsPanel compact />
            <div className="flex flex-wrap items-center justify-between gap-3 border-t pt-4">
              <Button type="button" variant="outline" disabled={skipping} onClick={() => void completeOnboarding("Workspace setup finished.")}>
                <Check aria-hidden /> Finish setup
              </Button>
              <Button type="button" disabled={skipping} onClick={() => setPhase("profile")}>
                Next: Your preferences <ArrowRight aria-hidden />
              </Button>
            </div>
          </div>
        ) : (
          <ProfileWizard mode="onboarding" onComplete={() => void goToTeamStep()} skipping={skipping} backToConnections={() => setPhase("connections")} />
        )}
      </main>
      <footer aria-hidden className="bg-plum-rule h-2.5 w-full" />
      <Toaster />
    </div>
  )
}

export function ProfilePageView() {
  return (
    <PageBody>
      <PageHeader
        title="Observer profile"
        description="The Observer answers routine questions the way you would. A few answers are enough; it learns the rest from yours."
        actions={
          <Link to="/" className="text-muted-foreground hover:text-foreground text-sm underline-offset-4 hover:underline">
            Back to conversations
          </Link>
        }
      />
      <div className="mx-auto max-w-3xl">
        <ProfileWizard mode="settings" />
      </div>
    </PageBody>
  )
}
