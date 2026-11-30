import { CheckCircle, GithubLogo, PencilSimple } from "@phosphor-icons/react"
import { useEffect, useState, type FormEvent } from "react"

import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { Input } from "@/components/optics/input"
import { Spinner } from "@/components/optics/spinner"
import { Label } from "@/components/optics/label"
import { api, type Form } from "@/api/client"
import type { GitHubOwnersResponse } from "@/api/types"
import { readCache, writeCache } from "@/lib/cache"

const OWNERS_PATH = "/api/github/owners"

const selectClass =
  "bg-background focus-visible:border-ring focus-visible:ring-ring/30 h-9 max-w-40 min-w-0 shrink-0 rounded-md border px-2 font-mono text-xs outline-none focus-visible:ring-[2px] disabled:cursor-not-allowed disabled:opacity-50"

/**
 * The GitHub accounts a repository can go to: the person's own login first, then the organisations they belong to where
 * the GitHub App is installed. Never a fixed factory organisation. Until GitHub answers it is the conversation's owner.
 */
function useRepoOwners(githubOwner: string | undefined, active: boolean): string[] {
  const [owners, setOwners] = useState<GitHubOwnersResponse | null>(() => readCache<GitHubOwnersResponse>(OWNERS_PATH))
  useEffect(() => {
    if (!active || owners) return
    const ctl = new AbortController()
    api.get<GitHubOwnersResponse>(OWNERS_PATH, ctl.signal).then(
      (res) => {
        if (ctl.signal.aborted || typeof res?.login !== "string") return
        writeCache(OWNERS_PATH, res)
        setOwners(res)
      },
      () => undefined,
    )
    return () => ctl.abort()
  }, [active, owners])
  const orgs = Array.isArray(owners?.orgs) ? owners.orgs : []
  return [...new Set([owners?.login || githubOwner, githubOwner, ...orgs].filter((o): o is string => Boolean(o)))]
}

export function RepoNameCard({
  id,
  suggestedName,
  confirmed,
  githubOwner,
  value,
  onValueChange,
  disabled,
  saving,
  run,
}: {
  id: string
  suggestedName: string
  confirmed: boolean
  githubOwner?: string
  value: string
  onValueChange: (next: string) => void
  disabled: boolean
  saving: boolean
  run: (path: string, form?: Form, notice?: string) => Promise<boolean>
}) {
  const [editing, setEditing] = useState(!confirmed)
  const [chosenOwner, setChosenOwner] = useState<string | null>(null)
  const owners = useRepoOwners(githubOwner, !confirmed || editing)
  const owner = chosenOwner && owners.includes(chosenOwner) ? chosenOwner : (githubOwner || owners[0] || "")
  const slug = value.trim() || suggestedName || "new-project"
  const fullSlug = owner ? `${owner}/${slug}` : slug

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const clean = slug.trim()
    if (disabled || !clean) return
    const ok = await run(`/api/c/${id}/repo-name`, owner ? { name: clean, owner } : { name: clean }, `Repository name "${clean}" confirmed for GitHub.`)
    if (ok) {
      onValueChange(clean)
      setEditing(false)
    }
  }

  if (confirmed && !editing) {
    return (
      <Card className="bg-muted/30 items-start gap-2 px-3 py-2 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex min-w-0 items-center gap-2.5 text-sm">
          <CheckCircle className="text-success size-4 shrink-0" weight="fill" aria-hidden />
          <div className="min-w-0">
            <p className="font-medium wrap-anywhere">
              Draft repository:{" "}
              <span className="font-mono text-xs">{fullSlug}</span>
            </p>
            <p className="text-muted-foreground text-xs">
              Setup creates the GitHub repository after you confirm the plan.
            </p>
          </div>
        </div>
        <Button type="button" size="sm" variant="outline" disabled={disabled} onClick={() => setEditing(true)}>
          <PencilSimple aria-hidden /> Change name
        </Button>
      </Card>
    )
  }

  return (
    <Card className="bg-card gap-3 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <GithubLogo className="size-4 shrink-0" aria-hidden />
          <span className="text-sm font-semibold">Local draft project</span>
          <Badge variant="secondary">Not on GitHub yet</Badge>
        </div>
        <span className="text-muted-foreground font-mono text-xs">{fullSlug}</span>
      </div>
      <p className="text-muted-foreground text-xs text-pretty">
        No project was picked, so the factory starts a new one. Confirm the GitHub repository name below or change it.
      </p>
      <form onSubmit={(e) => void submit(e)} className="flex flex-col gap-2 sm:flex-row sm:items-end">
        <div className="grid flex-1 gap-1">
          <Label htmlFor="draft-repo-name" className="text-xs">
            Suggested GitHub repository name (lower-case letters, digits and dashes)
          </Label>
          <div className="flex items-center gap-1.5">
            {owner && (
              <>
                <select className={selectClass} value={owner} disabled={disabled} onChange={(e) => setChosenOwner(e.target.value)} aria-label="GitHub owner">
                  {owners.map((o) => (
                    <option key={o} value={o}>
                      {o}
                    </option>
                  ))}
                </select>
                <span className="text-muted-foreground font-mono text-xs" aria-hidden>
                  /
                </span>
              </>
            )}
            <Input
              id="draft-repo-name"
              value={value}
              disabled={disabled}
              onChange={(e) => onValueChange(e.target.value)}
              required
              pattern="[a-z0-9][a-z0-9\-]{1,40}"
              placeholder={suggestedName || "new-project"}
              autoComplete="off"
              className="font-mono text-xs"
            />
          </div>
        </div>
        <div className="flex items-center gap-2">
          {confirmed && (
            <Button type="button" variant="ghost" size="sm" disabled={disabled} onClick={() => setEditing(false)}>
              Cancel
            </Button>
          )}
          <Button type="submit" size="sm" disabled={disabled} aria-busy={saving}>
            {saving ? <Spinner size="size-4" aria-hidden /> : <CheckCircle aria-hidden />} Confirm repo name
          </Button>
        </div>
      </form>
    </Card>
  )
}
