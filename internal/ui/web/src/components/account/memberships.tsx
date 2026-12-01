import { Plus } from "@phosphor-icons/react"
import { useState } from "react"
import { Link, useNavigate } from "react-router"

import type { AccountSettingsPage } from "@/api/types"
import { SettingsGroup, SettingsRow, SettingsRows } from "@/components/account/settings-group"
import { Button } from "@/components/optics/button"
import { useApp } from "@/lib/store"
import { CreateTeamDialog } from "@/pages/team"

const shownProjects = 6

const levelWord = (level: string) => (level === "editor" ? "Can edit" : "Can read")

/** The teams you are in and the projects you can open, each with the one thing you can do next. */
export function Memberships({ d }: { d: AccountSettingsPage }) {
  const navigate = useNavigate()
  const setActiveTeam = useApp((s) => s.setActiveTeam)
  const [createOpen, setCreateOpen] = useState(false)
  const [allProjects, setAllProjects] = useState(false)
  const projects = allProjects ? d.projects : d.projects.slice(0, shownProjects)
  const everything = d.projects.length > 0 && d.projects.every((p) => p.via === "operator")

  return (
    <>
      <CreateTeamDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        onCreated={(slug) => {
          setActiveTeam(slug)
          navigate(`/t/${encodeURIComponent(slug)}/people`)
        }}
      />
      <SettingsGroup id="teams" title="Teams">
        {d.teams.length === 0 ? (
          <div className="flex flex-wrap items-center justify-between gap-3 border-y py-4">
            <p className="text-muted-foreground text-sm">None yet.</p>
            <Button type="button" size="sm" onClick={() => setCreateOpen(true)}>
              <Plus aria-hidden /> Create a team
            </Button>
          </div>
        ) : (
          <>
            <SettingsRows label="Your teams">
              {d.teams.map((t) => (
                <SettingsRow
                  key={t.slug}
                  title={
                    <Link to={`/t/${encodeURIComponent(t.slug)}`} className="hover:underline">
                      {t.name}
                    </Link>
                  }
                  detail={
                    <>
                      {t.memberCount} {t.memberCount === 1 ? "person" : "people"} · <span className="capitalize">{t.role}</span>
                    </>
                  }
                  action={
                    t.canManage && (
                      <Button render={<Link to={`/t/${encodeURIComponent(t.slug)}/people`} />} variant="outline" size="sm">
                        Manage people
                      </Button>
                    )
                  }
                />
              ))}
            </SettingsRows>
            <Button type="button" variant="ghost" size="sm" className="mt-3" onClick={() => setCreateOpen(true)}>
              <Plus aria-hidden /> Create another team
            </Button>
          </>
        )}
      </SettingsGroup>

      <SettingsGroup id="projects" title="Projects">
        {d.projects.length === 0 ? (
          <p className="text-muted-foreground border-y py-4 text-sm">None yet.</p>
        ) : (
          <>
            <SettingsRows label="Your projects">
              {projects.map((p) => (
                <SettingsRow
                  key={p.name}
                  title={
                    <Link to={`/p/${encodeURIComponent(p.name)}`} className="font-mono hover:underline">
                      {p.name}
                    </Link>
                  }
                  detail={everything ? undefined : p.via === "operator" ? "Operator access" : p.via === "team" && p.team ? `Through team ${p.team.name}` : "Shared with you directly"}
                  action={everything ? undefined : <span className="text-muted-foreground text-sm">{levelWord(p.level)}</span>}
                />
              ))}
            </SettingsRows>
            {d.projects.length > shownProjects && (
              <Button type="button" variant="ghost" size="sm" className="mt-3" onClick={() => setAllProjects((v) => !v)}>
                {allProjects ? "Show fewer" : `Show all ${d.projects.length}`}
              </Button>
            )}
          </>
        )}
      </SettingsGroup>
    </>
  )
}
