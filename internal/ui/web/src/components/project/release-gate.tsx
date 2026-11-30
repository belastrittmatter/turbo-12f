import { Pause, Rocket } from "@phosphor-icons/react"
import { useState } from "react"
import { Link } from "react-router"

import { api } from "@/api/client"
import type { ProjectPage } from "@/api/types"
import { Confirm } from "@/components/confirm"
import { Button } from "@/components/optics/button"
import { toast } from "@/components/optics/sonner"
import { Outcome } from "@/components/project/outcome"
import { fetchHome } from "@/lib/home"
import { plainTitle } from "@/lib/text"
import { refreshProjects } from "@/lib/projects"
import { projectApi, projectPath } from "@/pages/project/shared"

/**
 * What is waiting to go live and the decisions that move it: sign off, hold, release. Nothing waiting is one quiet line;
 * something waiting is the page's ask, so it carries the kerb.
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
      <section aria-labelledby="release-waiting">
        <h2 id="release-waiting" className="text-lg font-semibold">
          Waiting to go live
        </h2>
        <p className="text-muted-foreground mt-2 text-sm text-pretty">{rel.reasons[0] || "Nothing is waiting to be released."}</p>
      </section>
    )
  }

  const failing = rel.checks.filter((c) => c.verdict.toLowerCase() !== "pass")
  const titleOf = (id: string) => plainTitle(d.requests.find((r) => r.id === id)?.title ?? id)
  const state = rel.state
  const factoryLinks = d.role !== "client" && d.level !== "client"

  return (
    <section aria-labelledby="release-waiting" className="bg-card relative overflow-hidden rounded-xl border shadow-xs">
      <span aria-hidden className={failing.length > 0 || state === "red" ? "kerb-danger absolute inset-y-0 left-0 w-1" : "kerb absolute inset-y-0 left-0 w-1"} />
      <div className="flex flex-wrap items-center justify-between gap-3 py-4 pr-5 pl-6">
        <div className="space-y-1">
          <h2 id="release-waiting" className="text-lg font-semibold">
            Waiting to go live
          </h2>
          {state === "green" ? <Outcome tone="success">Ready to release</Outcome> : state === "red" ? <Outcome tone="danger">Blocked</Outcome> : state === "unavailable" ? <Outcome tone="danger">Release unavailable</Outcome> : null}
        </div>
        {rel.canRelease && (
          <Confirm
            trigger={
              <Button disabled={busy}>
                <Rocket aria-hidden /> Release to everyone
              </Button>
            }
            title={`Release ${project} to everyone?`}
            description="This merges the staged project branch to production and marks all carried conversations as delivered."
            confirmLabel="Release to everyone"
            disabled={busy}
            onConfirm={() => run("merge", rel.primaryRequest ?? "")}
          />
        )}
      </div>
      <ul className="divide-y border-t">
        {rel.requests.map((req) => {
          const isPrimary = req.request === rel.primaryRequest
          return (
            <li key={req.request} className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 py-3 pr-5 pl-6">
              <div className="min-w-0">
                <Link to={`/c/${req.request}/signoff`} className="font-medium underline-offset-4 hover:underline">
                  {titleOf(req.request)}
                </Link>
                <p className="text-muted-foreground text-sm">{req.standing.charAt(0).toUpperCase() + req.standing.slice(1)}</p>
              </div>
              {isPrimary && (rel.canSignOff || rel.canHold) && (
                <div className="flex items-center gap-2">
                  {rel.canSignOff && (
                    <Button size="sm" disabled={busy} onClick={() => void run("signoff", req.request)}>
                      Sign off
                    </Button>
                  )}
                  {rel.canHold && (
                    <Confirm
                      trigger={
                        <Button variant="outline" size="sm" disabled={busy}>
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
              )}
            </li>
          )
        })}
      </ul>
      {(rel.reasons.length > 0 || rel.checks.length > 0) && (
        <div className="space-y-2 border-t py-3 pr-5 pl-6 text-sm">
          {rel.reasons.length > 0 && (
            <ul className="text-muted-foreground list-disc space-y-0.5 pl-4">
              {rel.reasons.map((r) => (
                <li key={r}>{r}</li>
              ))}
            </ul>
          )}
          {rel.checks.length > 0 && (
            <p className="flex flex-wrap items-center gap-x-3 gap-y-1">
              {failing.length === 0 ? <Outcome tone="success">{rel.checks.length === 1 ? "The check passes" : `All ${rel.checks.length} checks pass`}</Outcome> : <Outcome tone="danger">{`${failing.length} of ${rel.checks.length} checks fail: ${failing.map((c) => c.name).join(", ")}`}</Outcome>}
              {factoryLinks && (
                <Link to={projectPath(project, "ci")} className="text-primary underline-offset-4 hover:underline">
                  Open checks
                </Link>
              )}
            </p>
          )}
        </div>
      )}
    </section>
  )
}
