import { Link } from "react-router"

import { Button } from "@/components/optics/button"
import { PageBody, PageHeader } from "@/components/page"
import type { Page } from "@/lib/use-page"

/** What the server says to a client who opens a page for the team running the project. */
export const TEAM_ONLY_MESSAGE = "This page is for the team running the project."

/** True when the page is refused to this viewer: the server said so, or the project's role says they are a client. */
export function isTeamOnly(page: Page<object>): boolean {
  if (page.data) return (page.data as { role?: string }).role === "client"
  return page.error?.status === 403 && page.error.message === TEAM_ONLY_MESSAGE
}

/** Calm, not an error: nothing is broken, the page is not meant for a client. */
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
