import { Check, CaretUpDown, FolderSimple, FolderSimpleDashed, Plus, SquaresFour } from "@phosphor-icons/react"
import { useLocation, useNavigate } from "react-router"

import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/optics/dropdown-menu"
import { DraftPill } from "@/components/shell/marks"
import { FALLBACK_DRAFT_NAME, useSidebarModel } from "@/components/shell/sidebar-model"
import { usePlace } from "@/components/shell/use-place"
import { useTeamScope } from "@/lib/team-scope"

/** Names the project the page belongs to ("All projects" at the workspace level) and switches between projects. A new project that is not created yet shows its temporary name with a Draft mark. */
export function ProjectSwitcher() {
  const navigate = useNavigate()
  const { pathname } = useLocation()
  const place = usePlace()
  const scope = useTeamScope()
  const { drafts } = useSidebarModel()
  const current = place.kind === "project" ? place.name : ""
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
            {draftName && <DraftPill className="max-sm:hidden" />}
            <CaretUpDown className="text-muted-foreground size-3.5 shrink-0" aria-hidden />
          </button>
        }
      />
      <DropdownMenuContent align="start" className="max-h-96 w-auto min-w-64">
        <DropdownMenuLabel className="text-xs">Switch project</DropdownMenuLabel>
        <DropdownMenuItem onClick={() => navigate("/projects")}>
          <span className="flex flex-1 items-center justify-between gap-2">
            <span>All projects</span>
            {place.kind === "workspace" && pathname === "/projects" && <Check className="size-3.5" aria-hidden />}
          </span>
        </DropdownMenuItem>
        {drafts.length > 0 && <DropdownMenuSeparator />}
        {drafts.map((d) => (
          <DropdownMenuItem key={d.conv.id} onClick={() => navigate(`/c/${d.conv.id}`)}>
            <span className="flex flex-1 items-center justify-between gap-2">
              <span className="flex min-w-0 items-center gap-2">
                <span className="truncate font-mono text-[0.8125rem]">{d.name}</span>
                <DraftPill />
              </span>
              {place.kind === "draft" && place.conversation === d.conv.id && <Check className="size-3.5" aria-hidden />}
            </span>
          </DropdownMenuItem>
        ))}
        {listed.length > 0 && <DropdownMenuSeparator />}
        {listed.map((p) => (
          <ProjectItem key={p} name={p} current={current} onPick={() => navigate(`/p/${encodeURIComponent(p)}`)} />
        ))}
        {loose.length > 0 && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuLabel className="text-xs">Not in a team</DropdownMenuLabel>
            {loose.map((p) => (
              <ProjectItem key={p} name={p} current={current} onPick={() => navigate(`/p/${encodeURIComponent(p)}`)} />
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

function ProjectItem({ name, current, onPick }: { name: string; current: string; onPick: () => void }) {
  return (
    <DropdownMenuItem onClick={onPick}>
      <span className="flex flex-1 items-center justify-between gap-2">
        <span className="truncate font-mono text-[0.8125rem]">{name}</span>
        {name === current && <Check className="size-3.5" aria-hidden />}
      </span>
    </DropdownMenuItem>
  )
}
