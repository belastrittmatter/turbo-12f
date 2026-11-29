import { GithubLogo } from "@phosphor-icons/react"

import type { BoardPage } from "@/api/types"
import { automationIcons } from "@/components/board/board-column"
import { Button } from "@/components/optics/button"
import { Sheet, SheetDescription, SheetHeader, SheetPopup, SheetTitle } from "@/components/optics/sheet"
import { Switch } from "@/components/optics/switch"
import { safeGitHubURL } from "@/lib/board"
import { formatAgo } from "@/lib/format"

export function BoardSettings({
  open,
  onOpenChange,
  page,
  busyKey,
  syncing,
  onToggle,
  onSync,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  page: BoardPage
  busyKey: string
  syncing: boolean
  onToggle: (key: string, on: boolean) => void
  onSync: () => void
}) {
  const repoUrl = safeGitHubURL(page.repositoryUrl)
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetPopup className="w-full overflow-y-auto sm:max-w-md" aria-label="Board settings">
        <SheetHeader className="pr-12">
          <SheetTitle className="text-xl font-semibold tracking-tight">Board settings</SheetTitle>
          <SheetDescription>Choose which automations work for this project. They act as the person who triggered the sync, so only Editors can turn them on.</SheetDescription>
        </SheetHeader>
        <div className="space-y-6 px-4 pb-8">
          <section className="space-y-2">
            <h3 className="text-sm font-semibold">GitHub</h3>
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
                <p className="text-muted-foreground text-xs text-pretty">
                  Issues sync both ways: new GitHub issues arrive in Backlog, and issues you create or edit here are sent to GitHub. When both sides changed the same issue, the later edit wins and the board's history records it.
                </p>
                <p className="text-xs">
                  {page.sync.lastSyncedAt ? `Last synced ${formatAgo(page.sync.lastSyncedAt)}.` : "Not synced yet."}
                  {page.sync.error && <span className="text-danger"> {page.sync.error}</span>}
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
            <h3 className="text-sm font-semibold">How Confidence is calculated</h3>
            <p className="text-muted-foreground text-sm text-pretty">{page.confidenceFormula}</p>
          </section>
        </div>
      </SheetPopup>
    </Sheet>
  )
}
