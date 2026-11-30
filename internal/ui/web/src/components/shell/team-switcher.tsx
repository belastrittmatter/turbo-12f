import { Buildings, Check, CaretUpDown, Plus } from "@phosphor-icons/react"
import { useState } from "react"
import { useNavigate } from "react-router"

import { TeamIcon } from "@/components/avatar"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/optics/dropdown-menu"
import { useApp } from "@/lib/store"
import { useTeamScope } from "@/lib/team-scope"
import { CreateTeamDialog } from "@/pages/team"

const trigger =
  "border-sidebar-border bg-sidebar-accent/40 hover:bg-sidebar-accent focus-visible:ring-ring/50 flex h-9 w-full items-center justify-between gap-2 rounded-lg border px-2.5 text-sm font-medium outline-none focus-visible:ring-2"

/** The workspace level: which team's projects the tree lists. */
export function TeamSwitcher({ onNavigate }: { onNavigate: () => void }) {
  const navigate = useNavigate()
  const setActiveTeam = useApp((s) => s.setActiveTeam)
  const { teams, current } = useTeamScope()
  const [createOpen, setCreateOpen] = useState(false)
  return (
    <>
      {current ? (
        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <button type="button" aria-label="Switch team workspace" className={trigger}>
                <span className="flex min-w-0 items-center gap-2.5">
                  <TeamIcon icon={current.icon} name={current.name} className="size-5 text-[0.6875rem]" />
                  <span className="truncate">{current.name}</span>
                </span>
                <CaretUpDown className="text-muted-foreground size-4 shrink-0" aria-hidden />
              </button>
            }
          />
          <DropdownMenuContent align="start" className="min-w-56">
            <DropdownMenuLabel className="text-xs">Team workspace</DropdownMenuLabel>
            {teams.map((t) => (
              <DropdownMenuItem
                key={t.slug}
                onClick={() => {
                  setActiveTeam(t.slug)
                  onNavigate()
                  navigate(`/t/${encodeURIComponent(t.slug)}`)
                }}
              >
                <span className="flex flex-1 items-center justify-between gap-2">
                  <span className="flex min-w-0 items-center gap-2">
                    <TeamIcon icon={t.icon} name={t.name} className="size-5 text-[0.6875rem]" />
                    <span className="truncate">{t.name}</span>
                  </span>
                  <span className="text-muted-foreground flex items-center gap-1.5 text-xs">
                    <span>{t.projectCount}</span>
                    {current.slug === t.slug && <Check className="size-3.5" aria-hidden />}
                  </span>
                </span>
              </DropdownMenuItem>
            ))}
            <DropdownMenuSeparator />
            <DropdownMenuItem onClick={() => { onNavigate(); navigate(`/t/${encodeURIComponent(current.slug)}`) }}>
              <Buildings aria-hidden /> Manage team
            </DropdownMenuItem>
            <DropdownMenuItem onClick={() => setCreateOpen(true)}>
              <Plus aria-hidden /> Create team
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      ) : (
        <button type="button" aria-label="Create team" className={trigger} onClick={() => setCreateOpen(true)}>
          <span className="flex min-w-0 items-center gap-2.5">
            <Plus className="text-primary size-4 shrink-0" aria-hidden />
            <span className="truncate">Create team</span>
          </span>
        </button>
      )}
      <CreateTeamDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        onCreated={(slug) => {
          setActiveTeam(slug)
          onNavigate()
          navigate(`/t/${encodeURIComponent(slug)}`)
        }}
      />
    </>
  )
}
