import { useEffect } from "react"
import { useLocation, useSearchParams } from "react-router"

import type { ProjectPage } from "@/api/types"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { AboutProject } from "@/components/project-settings/about"
import { DangerZone } from "@/components/project-settings/danger-zone"
import { GarageNav, GarageSection, scrollToSection, type GarageSectionId } from "@/components/project-settings/section"
import { ProjectPreferencesPanel } from "@/components/project-preferences"
import { ProjectAccessPanel } from "@/components/project-share-dialog"
import { useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import { useApp } from "@/lib/store"
import { usePage } from "@/lib/use-page"
import { ProjectPageFrame, projectApi, useProjectName } from "@/pages/project/shared"
import { isTeamOnly, TeamOnlyPage } from "@/components/team-only"

const tabTarget: Record<string, GarageSectionId> = { general: "about", preferences: "settings", access: "access", danger: "danger" }

/** Settings are the garage: one page, grouped, with archive and delete last and set apart. */
export function ProjectSettingsPage() {
  useTopBarViewSwitch()
  const project = useProjectName()
  const detailed = useDetailed()
  const [params] = useSearchParams()
  const { hash } = useLocation()
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const page = usePage<ProjectPage>(projectApi(project))
  const ready = Boolean(page.data)

  const target = hash ? (hash.slice(1) as GarageSectionId) : tabTarget[params.get("tab") ?? ""]
  useEffect(() => {
    if (ready && target) scrollToSection(target === "danger" && !operator ? "about" : target)
  }, [ready, target, operator])

  const sections: { id: GarageSectionId; label: string }[] = [
    { id: "about", label: "About this project" },
    { id: "settings", label: "How the factory works" },
    { id: "access", label: "Who has access" },
    ...(operator ? [{ id: "danger" as const, label: "Archive or delete" }] : []),
  ]

  if (isTeamOnly(page)) return <TeamOnlyPage project={project} />

  return (
    <PageBody>
      <ProjectPageFrame project={project} title="Settings" description="Details, how the factory works on this project, and who can see it.">
        <div className="grid gap-x-12 gap-y-6 lg:grid-cols-[12rem_minmax(0,1fr)]">
          <GarageNav sections={sections} />
          <div className="mx-auto min-w-0 max-w-4xl">
            <Loaded page={page} skeleton={<PageSkeleton rows={2} />}>
              {(d) => (
                <>
                  <GarageSection id="about" title="About this project">
                    <AboutProject d={d} detailed={detailed} />
                  </GarageSection>
                  <GarageSection id="settings" title="How the factory works" description="The settings the factory follows for this project on staging. Only an Operator can change them.">
                    <ProjectPreferencesPanel key={project} project={project} detailed={detailed} />
                  </GarageSection>
                  <GarageSection id="access" title="Who has access" description="People you invite get their role across every conversation in this project.">
                    <div className="max-w-3xl">
                      <ProjectAccessPanel key={project} project={project} />
                    </div>
                  </GarageSection>
                  {operator && (
                    <GarageSection id="danger" title="Archive or delete" tone="danger" description="Keep these apart from everyday settings. Deleting cannot be undone.">
                      <DangerZone project={project} archived={Boolean(d.archived)} archivedAt={d.archivedAt} onChanged={page.refetch} />
                    </GarageSection>
                  )}
                </>
              )}
            </Loaded>
          </div>
        </div>
      </ProjectPageFrame>
    </PageBody>
  )
}
