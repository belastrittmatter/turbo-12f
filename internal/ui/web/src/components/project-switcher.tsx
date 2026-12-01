import { Check, CaretUpDown, FolderSimple, FolderSimpleDashed, Plus, SquaresFour } from "@phosphor-icons/react"
import type { ReactNode } from "react"
import { useLocation, useNavigate } from "react-router"

import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/optics/dropdown-menu"
import { DraftMark, NeedsCount } from "@/components/shell/marks"
import { FALLBACK_DRAFT_NAME, useSidebarModel } from "@/components/shell/sidebar-model"
import { usePlace } from "@/components/shell/use-place"
import { useTeamScope } from "@/lib/team-scope"
import { cn } from "@/lib/utils"

/** Names the project the page belongs to ("All projects" at the workspace level) and switches between projects. A new project that is not created yet shows its temporary name with a Draft mark. */
export function ProjectSwitcher() {
  const navigate = useNavigate()
  const { pathname } = useLocation()
  const place = usePlace()
  const scope = useTeamScope()
  const current = place.kind === "project" ? place.name : ""
  const { drafts, projects } = useSidebarModel(current)
  const needs = new Map(projects.map((p) => [p.name, p.needs]))
  const draftName = place.kind === "draft" ? place.name || FALLBACK_DRAFT_NAME : ""
  const own = current && !scope.own.includes(current) && !scope.unassigned.includes(current) ? [current, ...scope.own] : scope.own
  const loose = scope.current ? scope.unassigned : []
  const listed = [...own, ...(scope.current ? [] : scope.unassigned)]
  const label = current || draftName
  const Glyph = draftName ? FolderSimpleDashed : current ? FolderSimple : SquaresFour

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <button
            type="button"
            aria-label={draftName ? `Draft project: ${draftName}. Switch project` : current ? `Project: ${current}. Switch project` : "All projects. Switch project"}
            className="border-input bg-background hover:bg-accent focus-visible:ring-ring/50 flex h-8 max-w-80 min-w-0 shrink items-center gap-2 rounded-lg border px-2.5 text-sm font-medium outline-none focus-visible:ring-2"
          >
            <Glyph className="text-muted-foreground size-4 shrink-0" aria-hidden />
            <span className={label ? "truncate font-mono text-[0.8125rem]" : "truncate"}>{label || "All projects"}</span>
            {draftName && <DraftMark className="max-sm:hidden" />}
            <CaretUpDown className="text-muted-foreground size-3.5 shrink-0" aria-hidden />
          </button>
        }
      />
      <DropdownMenuContent align="start" className="max-h-96 w-auto min-w-64">
        <DropdownMenuItem onClick={() => navigate("/projects")}>
          <Row on={place.kind === "workspace" && pathname === "/projects"}>
            <span className="flex-1">All projects</span>
          </Row>
        </DropdownMenuItem>
        {drafts.length > 0 && <DropdownMenuSeparator />}
        {drafts.map((d) => (
          <DropdownMenuItem key={d.conv.id} onClick={() => navigate(`/c/${d.conv.id}`)}>
            <Row on={place.kind === "draft" && place.conversation === d.conv.id}>
              <span className="min-w-0 flex-1 truncate font-mono text-[0.8125rem]">{d.name}</span>
              <DraftMark />
              {d.needs > 0 && <NeedsCount count={d.needs} label="waiting on you" />}
            </Row>
          </DropdownMenuItem>
        ))}
        {listed.length > 0 && <DropdownMenuSeparator />}
        {listed.map((p) => (
          <ProjectItem key={p} name={p} on={p === current} needs={needs.get(p) ?? 0} onPick={() => navigate(`/p/${encodeURIComponent(p)}`)} />
        ))}
        {loose.length > 0 && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuLabel className="text-xs">Not in a team</DropdownMenuLabel>
            {loose.map((p) => (
              <ProjectItem key={p} name={p} on={p === current} needs={needs.get(p) ?? 0} onPick={() => navigate(`/p/${encodeURIComponent(p)}`)} />
            ))}
          </>
        )}
        <DropdownMenuSeparator />
        <DropdownMenuItem onClick={() => navigate("/")}>
          <Plus aria-hidden /> New project
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** One row of the menu: its content, then a check slot that stays reserved so the marks line up. */
function Row({ on, children }: { on: boolean; children: ReactNode }) {
  return (
    <span className="flex flex-1 items-center gap-2">
      {children}
      <Check className={cn("size-3.5 shrink-0", !on && "invisible")} aria-hidden />
    </span>
  )
}

function ProjectItem({ name, on, needs, onPick }: { name: string; on: boolean; needs: number; onPick: () => void }) {
  return (
    <DropdownMenuItem onClick={onPick}>
      <Row on={on}>
        <span className="min-w-0 flex-1 truncate font-mono text-[0.8125rem]">{name}</span>
        {needs > 0 && <NeedsCount count={needs} label="waiting on you" />}
      </Row>
    </DropdownMenuItem>
  )
}
