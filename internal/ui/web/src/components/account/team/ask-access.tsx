import { ArrowLeft, HandWaving } from "@phosphor-icons/react"
import { useCallback, useEffect, useState } from "react"
import { Link } from "react-router"

import { api, ApiError } from "@/api/client"
import type { TeamAskPage } from "@/api/types"
import { Button } from "@/components/optics/button"
import { toast } from "@/components/optics/sonner"
import { Spinner } from "@/components/optics/spinner"
import { PageHeader, PageSkeleton } from "@/components/page"
import { pollUnlessAway } from "@/lib/away"

const POLL_MS = 4000

/**
 * What someone sees when they open a team they are not on. Anyone signed in may ask; the team's admins see the request with a
 * short check code, compare it with the person and let them in. The page opens the team by itself once they do.
 */
export function AskAccess({ slug, onJoined }: { slug: string; onJoined: () => void }) {
  const path = `/api/t/${encodeURIComponent(slug)}/request`
  const [page, setPage] = useState<TeamAskPage | null>(null)
  const [missing, setMissing] = useState(false)
  const [busy, setBusy] = useState(false)

  const load = useCallback(
    async (signal?: AbortSignal) => {
      try {
        const next = await api.get<TeamAskPage>(path, signal)
        setPage(next)
        setMissing(false)
      } catch (err) {
        if (signal?.aborted) return
        if (err instanceof ApiError && err.status === 409) onJoined()
        else if (err instanceof ApiError && err.status === 404) setMissing(true)
      }
    },
    [path, onJoined],
  )

  const state = page?.state
  useEffect(() => {
    const ctl = new AbortController()
    void load(ctl.signal)
    const stopPolling = state === "asked" ? pollUnlessAway(() => void load(ctl.signal), POLL_MS) : undefined
    return () => {
      ctl.abort()
      stopPolling?.()
    }
  }, [load, state])

  const act = async (what: "ask" | "withdraw") => {
    setBusy(true)
    try {
      await api.post(what === "ask" ? path : `${path}/cancel`)
      await load()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "That did not go through.")
    } finally {
      setBusy(false)
    }
  }

  if (missing) {
    return (
      <div className="mx-auto max-w-xl pt-4 md:pt-[8vh]">
        <PageHeader title="No team here" description="This address does not belong to a team. Check the link, or go back to your workspace." />
        <Button render={<Link to="/" />}>
          <ArrowLeft aria-hidden /> Back to your workspace
        </Button>
      </div>
    )
  }
  if (!page) return <PageSkeleton rows={2} />

  return (
    <div className="mx-auto max-w-xl pt-4 md:pt-[8vh]">
      <PageHeader title={page.name} description={page.description} />
      {page.state === "none" ? (
        <div className="space-y-4">
          <p className="text-sm text-pretty">You are not on this team yet. Ask to join: its admins get your request with a short code, check it with you, and let you in.</p>
          <Button disabled={busy} onClick={() => void act("ask")}>
            <HandWaving aria-hidden /> Ask for access
          </Button>
        </div>
      ) : (
        <div className="space-y-5">
          <div className="border-y py-5">
            <p className="text-muted-foreground text-sm">Your check code</p>
            <p aria-label={`Your check code is ${page.code}`} className="mt-1 font-mono text-4xl font-semibold tracking-[0.3em] tabular-nums">
              {page.code}
            </p>
            <p className="mt-3 text-sm text-pretty">Tell a team admin this code. They check that it matches before they let you in.</p>
          </div>
          <div role="status" className="text-muted-foreground flex items-center gap-2 text-sm">
            <Spinner size="size-4" /> This page opens the team as soon as you are let in.
          </div>
          <Button variant="ghost" className="-ml-3" disabled={busy} onClick={() => void act("withdraw")}>
            <ArrowLeft aria-hidden /> Withdraw my request
          </Button>
        </div>
      )}
    </div>
  )
}
