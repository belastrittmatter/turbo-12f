import { WarningCircle } from "@phosphor-icons/react"
import { useCallback, useEffect, useState } from "react"

import { api } from "@/api/client"
import type { GitHubOwnersResponse } from "@/api/types"
import { Button } from "@/components/optics/button"
import { readCache, writeCache } from "@/lib/cache"

const OWNERS_PATH = "/api/github/owners"

/**
 * Where the person can create a GitHub repository, as GitHub sees it: their own login (ready only when the factory's
 * GitHub App is installed there on all repositories) and their organisations with such an installation.
 */
export function useGitHubOwners(active: boolean) {
  const [owners, setOwners] = useState<GitHubOwnersResponse | null>(() => readCache<GitHubOwnersResponse>(OWNERS_PATH))
  const [checking, setChecking] = useState(false)
  const load = useCallback((signal?: AbortSignal) => {
    setChecking(true)
    return api.get<GitHubOwnersResponse>(OWNERS_PATH, signal).then(
      (res) => {
        if (signal?.aborted || typeof res?.login !== "string") return
        writeCache(OWNERS_PATH, res)
        setOwners(res)
      },
      () => undefined,
    ).finally(() => setChecking(false))
  }, [])
  useEffect(() => {
    if (!active || owners) return
    const ctl = new AbortController()
    void load(ctl.signal)
    return () => ctl.abort()
  }, [active, owners, load])
  return { owners, checking, recheck: () => void load() }
}

/** GitHub refuses a new repository in an account where the App is not installed on all repositories: say so, link
 * the App's install page, and let the person check again once they installed it. */
export function GitHubAppNotice({
  login,
  installUrl,
  checking,
  recheck,
}: {
  login: string
  installUrl?: string
  checking: boolean
  recheck: () => void
}) {
  return (
    <div role="alert" className="border-warning/40 bg-warning/5 grid gap-2 rounded-md border px-3 py-2 text-xs">
      <p className="flex items-start gap-1.5 text-pretty">
        <WarningCircle className="text-warning mt-0.5 size-3.5 shrink-0" weight="fill" aria-hidden />
        <span>
          GitHub will refuse a new repository in <span className="font-mono">{login}</span>: the factory&apos;s GitHub App
          is not installed there on all repositories. Install it on <span className="font-mono">{login}</span> with
          &ldquo;All repositories&rdquo;, or pick an organisation where it is.
        </span>
      </p>
      <div className="flex flex-wrap items-center gap-2">
        {installUrl && (
          <a href={installUrl} target="_blank" rel="noreferrer" className="font-medium underline underline-offset-4">
            Install the App on {login}
          </a>
        )}
        <Button type="button" size="sm" variant="outline" disabled={checking} aria-busy={checking} onClick={recheck}>
          I installed it, check again
        </Button>
      </div>
    </div>
  )
}

/** The notice for a connected GitHub whose own account cannot take a new repository yet. */
export function GitHubAppCheck({ active }: { active: boolean }) {
  const { owners, checking, recheck } = useGitHubOwners(active)
  if (!active || !owners || owners.login_ready !== false || !owners.login) return null
  return <GitHubAppNotice login={owners.login} installUrl={owners.install_url} checking={checking} recheck={recheck} />
}
