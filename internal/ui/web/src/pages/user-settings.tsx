import { useEffect } from "react"
import { Navigate, useSearchParams } from "react-router"

import type { AccountSettingsPage } from "@/api/types"
import { DeleteAccount, OperatorTools } from "@/components/account/delete-account"
import { Memberships } from "@/components/account/memberships"
import { ProfileSettings } from "@/components/account/profile-settings"
import { SignInSettings } from "@/components/account/sign-in-settings"
import { toast } from "@/components/optics/sonner"
import { Loaded, PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { githubOutcome } from "@/lib/github-signin"
import { useApp } from "@/lib/store"
import { usePage } from "@/lib/use-page"

/** Settings is the garage: one page, grouped by what you are changing, with the dangerous group last. */
export function UserSettingsPageView() {
  const session = useApp((s) => s.session)
  const [params, setParams] = useSearchParams()
  const page = usePage<AccountSettingsPage>("/api/account/settings", 15000)
  const githubCode = params.get("github")
  useEffect(() => {
    const outcome = githubOutcome(githubCode)
    if (!outcome) return
    if (outcome.ok) toast.success(outcome.message)
    else toast.error(outcome.message)
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev)
        next.delete("github")
        return next
      },
      { replace: true },
    )
  }, [githubCode, setParams])

  if (params.get("tab") === "observer") return <Navigate to="/observer?tab=profile" replace />
  if (!session?.signedIn) return null

  return (
    <PageBody>
      <PageHeader title="Settings" description="Your details, how you sign in, and the teams and projects you belong to." />
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => (
          <div className="divide-y">
            <ProfileSettings key={`${d.displayName ?? ""}|${d.handle ?? ""}`} d={d} refetch={page.refetch} />
            <SignInSettings d={d} refetch={page.refetch} />
            <Memberships d={d} />
            {d.operator && <OperatorTools />}
            <DeleteAccount d={d} refetch={page.refetch} />
          </div>
        )}
      </Loaded>
    </PageBody>
  )
}
