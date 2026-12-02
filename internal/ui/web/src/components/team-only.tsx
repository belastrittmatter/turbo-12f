import { Link } from "react-router"

import { Button } from "@/components/optics/button"
import { PageBody, PageHeader } from "@/components/page"
import type { Page } from "@/lib/use-page"

export const TEAM_ONLY_MESSAGE = "This page is for the team running the project."

export function isTeamOnly(page: Page<object>): boolean {
  if (page.data) return (page.data as { role?: string }).role === "client"
  return page.error?.status === 403 && page.error.message === TEAM_ONLY_MESSAGE
}

export function TeamOnlyPage({ project }: { project: string }) {
  return (
    <PageBody narrow>
      <div className="mx-auto max-w-xl pt-4 md:pt-[8vh]">
        <PageHeader title={TEAM_ONLY_MESSAGE} description="Everything you need to follow your requests is on the project overview, the board and the conversations." />
        <Button render={<Link to={`/p/${encodeURIComponent(project)}`} />}>
          Back to the project
        </Button>
      </div>
    </PageBody>
  )
}
