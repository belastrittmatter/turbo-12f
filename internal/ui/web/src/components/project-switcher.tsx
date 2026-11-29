import { Check, CaretUpDown, FolderSimple, Plus, SquaresFour } from "@phosphor-icons/react"
import { useNavigate } from "react-router"

import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/optics/dropdown-menu"
import { useNavContext } from "@/lib/nav-context"
import { useTeamScope } from "@/lib/team-scope"

/** Names the project the page belongs to ("All projects" at the workspace level) and switches between projects. */
export function ProjectSwitcher() {
  const navigate = useNavigate()
  const nav = useNavContext()
  const scope = useTeamScope()
  const current = nav.kind === "home" ? "" : nav.product
  const own = current && !scope.own.includes(current) && !scope.unassigned.includes(current) ? [current, ...scope.own] : scope.own
  const loose = scope.current ? scope.unassigned : []
  const listed = [...own, ...(scope.current ? [] : scope.unassigned)]

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <button
            type="button"
            aria-label={current ? `Project: ${current}. Switch project` : "All projects. Switch project"}
            className="border-input bg-background hover:bg-accent focus-visible:ring-ring/50 flex h-8 max-w-56 min-w-0 shrink-0 items-center gap-2 rounded-lg border px-2.5 text-sm font-medium outline-none focus-visible:ring-2"
          >
            {current ? <FolderSimple className="text-muted-foreground size-4 shrink-0" aria-hidden /> : <SquaresFour className="text-muted-foreground size-4 shrink-0" aria-hidden />}
            <span className={current ? "truncate font-mono text-[0.8125rem]" : "truncate"}>{current || "All projects"}</span>
            <CaretUpDown className="text-muted-foreground size-3.5 shrink-0" aria-hidden />
          </button>
        }
      />
      <DropdownMenuContent align="start" className="max-h-96 w-auto min-w-60">
        <DropdownMenuLabel className="text-xs">Switch project</DropdownMenuLabel>
        <DropdownMenuItem onClick={() => navigate("/")}>
          <span className="flex flex-1 items-center justify-between gap-2">
            <span>All projects</span>
            {!current && <Check className="size-3.5" aria-hidden />}
          </span>
        </DropdownMenuItem>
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
