import { GithubLogo } from "@phosphor-icons/react"

import type { BoardPage } from "@/api/types"
import { automationIcons } from "@/components/board/board-column"
import { Button } from "@/components/optics/button"
import { Sheet, SheetHeader, SheetPopup, SheetTitle } from "@/components/optics/sheet"
import { Switch } from "@/components/optics/switch"
import { toneClasses } from "@/components/status"
import { InfoTip } from "@/components/ui-kit"
import { githubUnreadable, safeGitHubURL } from "@/lib/board"
import { formatAgo } from "@/lib/format"
import { cn } from "@/lib/utils"

/** The one line that says what is wrong with the board's GitHub sync, or "" when the last sync was clean. */
function syncProblem(error: string | undefined, warnings: string[], failure: string): string {
  if (githubUnreadable(warnings)) return `GitHub not read. ${warnings.join(" ")}`
  return failure || warnings.join(" ") || error || ""
}

export function BoardSettings({
  open,
  onOpenChange,
  page,
  busyKey,
  syncing,
  warnings,
  failure,
  onToggle,
  onSync,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  page: BoardPage
  busyKey: string
  syncing: boolean
  /** What the last sync in this browser returned or why it failed; empty when it was clean. */
  warnings: string[]
  failure: string
  onToggle: (key: string, on: boolean) => void
  onSync: () => void
}) {
  const repoUrl = safeGitHubURL(page.repositoryUrl)
  const problem = syncProblem(page.sync.error, warnings, failure)
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetPopup className="w-full overflow-y-auto sm:max-w-md" aria-label="Board settings">
        <SheetHeader className="pr-12">
          <SheetTitle className="text-xl font-semibold tracking-tight">Board settings</SheetTitle>
        </SheetHeader>
        <div className="space-y-6 px-4 pb-8">
          <section className="space-y-2">
            <h3 className="flex items-center gap-1 text-sm font-semibold">
              GitHub
              <InfoTip label="GitHub sync">Issues sync both ways: new GitHub issues arrive in Backlog, and issues you create or edit here are sent to GitHub. When both sides changed the same issue, the later edit wins and the board's history records it.</InfoTip>
            </h3>
            {page.repository ? (
              <div className="space-y-2 rounded-lg border p-3 text-sm">
                <p className="flex items-center gap-1.5">
                  <GithubLogo className="size-4" weight="fill" aria-hidden />
                  {repoUrl ? (
                    <a href={repoUrl} target="_blank" rel="noreferrer" className="font-medium underline-offset-2 hover:underline">
                      {page.repository}
                    </a>
                  ) : (
                    page.repository
                  )}
                </p>
                <p className="flex items-center gap-1.5 text-xs">
                  <span aria-hidden className={cn("size-1.5 shrink-0 rounded-full", problem ? toneClasses.warn.dot : toneClasses.neutral.dot)} />
                  {problem ? (
                    <span className="min-w-0 text-pretty">{problem}</span>
                  ) : (
                    <span className="text-muted-foreground">{page.sync.lastSyncedAt ? `Synced ${formatAgo(page.sync.lastSyncedAt)}` : "Not synced yet"}</span>
                  )}
                </p>
                <Button type="button" variant="outline" size="sm" disabled={syncing} onClick={onSync}>
                  {syncing ? "Syncing…" : "Sync now"}
                </Button>
              </div>
            ) : (
              <p className="text-muted-foreground rounded-lg border p-3 text-sm text-pretty">This project has no GitHub repository, so issues live on the board only. Publish the project to GitHub to sync them.</p>
            )}
          </section>
          {page.columns.map((c) => (
            <section key={c.id} className="space-y-1">
              <h3 className="text-sm font-semibold">{c.name}</h3>
              <ul className="divide-y rounded-lg border">
                {c.automations.map((a) => {
                  const Glyph = automationIcons[a.icon]
                  return (
                    <li key={a.key} className="flex items-start gap-3 px-3 py-2.5">
                      {Glyph && <Glyph className="mt-0.5 size-4 shrink-0" aria-hidden />}
                      <div className="min-w-0 flex-1">
                        <p className="text-sm">{a.label}</p>
                        <p className="text-muted-foreground mt-0.5 text-xs text-pretty">
                          {!a.available
                            ? a.reason
                            : a.lastNote
                              ? `${a.lastNote}${a.lastRun ? `, ${formatAgo(a.lastRun)}` : ""}`
                              : a.enabled
                                ? "On. It has not acted yet."
                                : "Off."}
                        </p>
                      </div>
                      <Switch
                        checked={a.enabled}
                        disabled={!page.canEdit || !a.available || busyKey === a.key}
                        onCheckedChange={(on) => onToggle(a.key, on)}
                        aria-label={`${a.label} (settings): ${a.enabled ? "on" : "off"}`}
                      />
                    </li>
                  )
                })}
              </ul>
            </section>
          ))}
          <section className="space-y-2">
            <h3 className="text-sm font-semibold">Confidence</h3>
            <p className="text-muted-foreground text-sm text-pretty">{page.confidenceFormula}</p>
          </section>
        </div>
      </SheetPopup>
    </Sheet>
  )
}
