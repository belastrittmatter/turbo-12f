import { Eye } from "@phosphor-icons/react"
import { useMemo, useState } from "react"

import type { ObserverEntry, ObserverKind } from "@/api/types"
import { MoreButton } from "@/components/evidence/frame"
import { ObserverEntryCard, observerKinds } from "@/components/observer-shared"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { Chips, SearchInput } from "@/components/ui-kit"
import { matches } from "@/lib/format"

const FIRST_SHOWN = 8
/** Below this many decisions there is nothing worth searching. */
const FILTER_FROM = 6

type KindFilter = "all" | "chat" | "build" | "command" | "release"

function matchesKindFilter(kind: ObserverKind, filter: KindFilter): boolean {
  if (filter === "all") return true
  if (filter === "chat") return kind === "answer" || kind === "confirm"
  if (filter === "build") return kind === "build" || kind === "approve-part" || kind === "stuck"
  if (filter === "command") return kind === "command"
  return kind === "signoff" || kind === "hold" || kind === "release"
}

/** What Observer decided, newest first. Filters appear only once there is something to filter. */
export function ObserverHistory({ log }: { log: ObserverEntry[] }) {
  const [query, setQuery] = useState("")
  const [kind, setKind] = useState<KindFilter>("all")
  const [project, setProject] = useState("all")
  const [all, setAll] = useState(false)

  const projects = useMemo(() => [...new Set(log.flatMap((e) => (e.project ? [e.project] : [])))].sort(), [log])
  const shown = useMemo(
    () =>
      log.filter((e) => {
        if (!matchesKindFilter(e.kind, kind)) return false
        if (project !== "all" && e.project !== project) return false
        return matches(query, e.request, e.project ?? "", e.chosen, e.text, e.reason, observerKinds[e.kind].label)
      }),
    [log, kind, project, query],
  )

  if (log.length === 0) {
    return (
      <Empty className="border py-8">
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <Eye />
          </EmptyMedia>
          <EmptyTitle>No decisions yet</EmptyTitle>
          <EmptyDescription>Once Observer is watching and answers for you, each decision shows up here with its reason.</EmptyDescription>
        </EmptyHeader>
      </Empty>
    )
  }

  const filtering = query !== "" || kind !== "all" || project !== "all"
  const visible = all || filtering ? shown : shown.slice(0, FIRST_SHOWN)

  return (
    <div className="grid gap-4">
      {log.length > FILTER_FROM && (
      <div className="flex flex-wrap items-center gap-2">
        <SearchInput value={query} onChange={setQuery} label="Search decisions" placeholder="Search decisions and reasons…" className="w-full sm:w-72" />
        <Chips
          label="Decision type"
          value={kind}
          onChange={setKind}
          options={[
            { value: "all", label: "All" },
            { value: "chat", label: "Answers" },
            { value: "build", label: "Builds" },
            { value: "command", label: "Commands" },
            { value: "release", label: "Releases" },
          ]}
        />
        {projects.length > 1 && (
          <Select value={project} onValueChange={(v) => setProject(String(v ?? "all"))} items={[{ value: "all", label: "All projects" }, ...projects.map((p) => ({ value: p, label: p }))]}>
            <SelectTrigger aria-label="Project" className="h-8 w-44 text-sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">All projects</SelectItem>
              {projects.map((p) => (
                <SelectItem key={p} value={p}>
                  {p}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
      </div>
      )}
      {shown.length === 0 ? (
        <p className="text-muted-foreground py-4 text-sm">Nothing matches. Clear the search or a filter to see every decision.</p>
      ) : (
        <ul className="grid gap-4 divide-y [&>li]:pt-4 [&>li:first-child]:pt-0">
          {visible.map((e, i) => (
            <ObserverEntryCard key={`${e.at}-${e.kind}-${e.item}-${i}`} entry={e} />
          ))}
        </ul>
      )}
      {!filtering && <MoreButton hidden={shown.length - visible.length} open={all} noun="decisions" onClick={() => setAll((v) => !v)} />}
    </div>
  )
}
