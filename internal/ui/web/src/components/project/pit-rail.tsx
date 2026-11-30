import { ArrowRight } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { ProjectPage } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Outcome } from "@/components/project/outcome"
import { formatAgo, formatNumber } from "@/lib/format"
import { plainTitle } from "@/lib/text"
import { cn } from "@/lib/utils"
import { projectPath } from "@/pages/project/shared"

/** The last thing that went live, on the chequered ground that means finished, and what is lined up to follow it. */
export function LatestRelease({ project, release }: { project: string; release: ProjectPage["release"] }) {
  const latest = release.delivered[0]
  const next = release.state === "green" && (release.canRelease || release.canSignOff)
  return (
    <section aria-labelledby="latest-release" className="space-y-3">
      <h2 id="latest-release" className="text-lg font-semibold">
        Latest release
      </h2>
      {latest ? (
        <div className="relative overflow-hidden rounded-lg border p-4">
          <span aria-hidden className="chequered pointer-events-none absolute inset-y-0 right-0 w-28 [mask-image:linear-gradient(to_left,black,transparent)]" />
          <div className="relative space-y-1">
            <Link to={`/c/${latest.request}/signoff`} className="line-clamp-2 font-medium text-pretty underline-offset-4 hover:underline">
              {plainTitle(latest.title)}
            </Link>
            <p className="text-muted-foreground text-sm">
              Went live {latest.at > 0 ? formatAgo(latest.at) : "at a time we did not record"}
              {latest.by ? ` by ${latest.by}` : ""}.
            </p>
          </div>
        </div>
      ) : (
        <p className="text-muted-foreground text-sm text-pretty">Nothing has gone live from this project yet.</p>
      )}
      {next && (
        <p className="text-sm text-pretty">
          A new version is ready to go live.{" "}
          <Link to={projectPath(project, "deployments")} className="text-primary font-medium underline-offset-4 hover:underline">
            Review and release
          </Link>
        </p>
      )}
      <Button render={<Link to={projectPath(project, "deployments")} />} nativeButton={false} variant="ghost" size="sm" className="-ml-2">
        All releases <ArrowRight aria-hidden />
      </Button>
    </section>
  )
}

/** Whether the checks on the staged work pass, with the way to the details when they do not. */
export function ChecksHealth({ project, release, showChecks = true }: { project: string; release: ProjectPage["release"]; showChecks?: boolean }) {
  const checks = release.checks
  const failing = checks.filter((c) => c.verdict.toLowerCase() !== "pass")
  const blocked = release.state === "red" || release.state === "unavailable"
  const bad = failing.length > 0 || (blocked && checks.length === 0)
  return (
    <section aria-labelledby="checks-health" className="space-y-3">
      <h2 id="checks-health" className="text-lg font-semibold">
        Checks
      </h2>
      <div className={cn("relative space-y-1.5", bad && "pl-4")}>
        {bad && <span aria-hidden className="kerb-danger absolute inset-y-0 left-0 w-1" />}
        {checks.length === 0 ? (
          blocked ? (
            <>
              <Outcome tone="danger">Release is blocked</Outcome>
              <p className="text-muted-foreground text-sm text-pretty">{release.reasons[0] ?? "The release cannot go ahead."}</p>
            </>
          ) : (
            <p className="text-muted-foreground text-sm text-pretty">Nothing is lined up for release, so no checks are running.</p>
          )
        ) : failing.length === 0 ? (
          <Outcome tone="success">{checks.length === 1 ? "The check passes" : `All ${formatNumber(checks.length)} checks pass`}</Outcome>
        ) : (
          <>
            <Outcome tone="danger">{`${formatNumber(failing.length)} of ${formatNumber(checks.length)} ${checks.length === 1 ? "check fails" : "checks fail"}`}</Outcome>
            <ul className="text-muted-foreground text-sm">
              {failing.slice(0, 4).map((c) => (
                <li key={c.name}>{c.name}</li>
              ))}
            </ul>
            {release.reasons[0] && <p className="text-muted-foreground text-sm text-pretty">{release.reasons[0]}</p>}
          </>
        )}
      </div>
      {showChecks && (
        <Button render={<Link to={projectPath(project, "ci")} />} nativeButton={false} variant={bad ? "outline" : "ghost"} size="sm" className={bad ? undefined : "-ml-2"}>
          Open checks <ArrowRight aria-hidden />
        </Button>
      )}
    </section>
  )
}
