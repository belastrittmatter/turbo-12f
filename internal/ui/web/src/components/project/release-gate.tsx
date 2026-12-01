import { CheckCircle, Pause, Rocket } from "@phosphor-icons/react"
import { useState } from "react"
import { Link } from "react-router"

import { api } from "@/api/client"
import type { ProjectPage } from "@/api/types"
import { Confirm } from "@/components/confirm"
import { Button } from "@/components/optics/button"
import { toast } from "@/components/optics/sonner"
import { checksStanding, DotWord, EmptyLine, releaseStanding } from "@/components/project/standing"
import type { Tone } from "@/components/status"
import { Tile } from "@/components/ui-kit"
import { fetchHome } from "@/lib/home"
import { refreshProjects } from "@/lib/projects"
import { plainTitle } from "@/lib/text"
import { projectApi, projectPath } from "@/pages/project/shared"

/** A conversation's standing, as the server words it ("waiting for sign-off"), as a status tone. */
function standingTone(standing: string): Tone {
  const s = standing.toLowerCase()
  if (s.startsWith("signed off")) return "success"
  if (s.includes("waiting") || s.startsWith("not signed")) return "warn"
  return "neutral"
}

/**
 * What is waiting to go live and the decisions that move it: sign off, hold, release. Each conversation is a dot, a
 * word and the way to its sign-off page; the buttons act on the one the release carries. Something waiting is the
 * page's ask, so it carries the kerb.
 */
export function ReleaseGate({ project, d, onRefetch }: { project: string; d: ProjectPage; onRefetch: () => void }) {
  const [busy, setBusy] = useState(false)
  const rel = d.release

  const run = async (verb: "signoff" | "hold" | "merge", request: string, why?: string): Promise<boolean> => {
    setBusy(true)
    try {
      const body: Record<string, string> = { verb }
      if (request) body.request = request
      if (why) body.why = why
      await api.post(`${projectApi(project)}/release`, body)
      toast.success(verb === "merge" ? `Released ${project}.` : verb === "signoff" ? "Signed off." : "Held back.")
      await Promise.all([fetchHome().catch(() => undefined), refreshProjects()])
      onRefetch()
      return true
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "The release action did not go through.")
      return false
    } finally {
      setBusy(false)
    }
  }

  if (rel.requests.length === 0) {
    return (
      <Tile id="release-waiting" title="Waiting">
        <EmptyLine icon={CheckCircle} tone="success">
          Nothing is waiting
        </EmptyLine>
      </Tile>
    )
  }

  const standing = releaseStanding(rel)
  const showStanding = !rel.requests.some((r) => r.standing.toLowerCase() === standing.word.toLowerCase())
  const checks = checksStanding(rel.checks)
  const titleOf = (id: string) => plainTitle(d.requests.find((r) => r.id === id)?.title ?? id)
  const factoryLinks = d.role !== "client" && d.level !== "client"
  const checkWord = (
    <DotWord tone={checks.tone} tip={checks.failing.length > 0 ? checks.failing.join(", ") : rel.checks.map((c) => c.name).join(", ")}>
      {checks.word}
    </DotWord>
  )

  return (
    <Tile
      id="release-waiting"
      title="Waiting"
      meta={rel.requests.length}
      className="relative overflow-hidden"
      action={
        rel.canRelease && (
          <Confirm
            trigger={
              <Button size="sm" disabled={busy}>
                <Rocket aria-hidden /> Release to everyone
              </Button>
            }
            title={`Release ${project} to everyone?`}
            description="This merges the staged project branch to production and marks all carried conversations as delivered."
            confirmLabel="Release to everyone"
            disabled={busy}
            onConfirm={() => run("merge", rel.primaryRequest ?? "")}
          />
        )
      }
    >
      <span aria-hidden className={checks.failing.length > 0 ? "kerb-danger absolute inset-y-0 left-0 w-1" : "kerb absolute inset-y-0 left-0 w-1"} />
      <dl className="grid grid-cols-[auto_1fr] items-center gap-x-6 gap-y-1.5 text-sm empty:hidden">
        {showStanding && (
          <>
            <dt className="text-muted-foreground">Release</dt>
            <dd className="justify-self-end">
              <DotWord tone={standing.tone} tip={standing.why}>
                {standing.word}
              </DotWord>
            </dd>
          </>
        )}
        {rel.checks.length > 0 && (
          <>
            <dt className="text-muted-foreground">Checks</dt>
            <dd className="flex items-center gap-3 justify-self-end">
              {factoryLinks ? (
                <Link to={projectPath(project, "ci")} className="hover:underline">
                  {checkWord}
                </Link>
              ) : (
                checkWord
              )}
              <span className="text-muted-foreground text-xs tabular-nums">{checks.ratio}</span>
            </dd>
          </>
        )}
      </dl>
      <ul className="-mx-4 -mb-4 divide-y border-t">
        {rel.requests.map((req) => {
          const isPrimary = req.request === rel.primaryRequest
          return (
            <li key={req.request} className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3">
              <Link to={`/c/${req.request}/signoff`} className="min-w-0 flex-1 basis-56 truncate font-medium underline-offset-4 hover:underline">
                {titleOf(req.request)}
              </Link>
              <div className="flex items-center gap-3">
                <DotWord tone={standingTone(req.standing)} tip={isPrimary && !showStanding ? standing.why : undefined}>
                  {req.standing.charAt(0).toUpperCase() + req.standing.slice(1)}
                </DotWord>
                {isPrimary && rel.canSignOff && (
                  <Button size="sm" variant="outline" disabled={busy} onClick={() => void run("signoff", req.request)}>
                    Sign off
                  </Button>
                )}
                {isPrimary && rel.canHold && (
                  <Confirm
                    trigger={
                      <Button variant="ghost" size="sm" disabled={busy}>
                        <Pause aria-hidden /> Hold
                      </Button>
                    }
                    title="Hold back this release?"
                    description="Explain why staging should wait before releasing."
                    confirmLabel="Hold back"
                    field={{ label: "Why hold?" }}
                    disabled={busy}
                    onConfirm={(why) => run("hold", req.request, why)}
                  />
                )}
              </div>
            </li>
          )
        })}
      </ul>
    </Tile>
  )
}
