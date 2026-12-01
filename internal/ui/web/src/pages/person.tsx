import { At, Camera, CalendarBlank, Envelope } from "@phosphor-icons/react"
import { Link, Navigate, useParams } from "react-router"

import type { PersonProfile } from "@/api/types"
import { PictureEditor } from "@/components/account/avatar-editor"
import { Avatar, TeamIcon } from "@/components/avatar"
import { Button } from "@/components/optics/button"
import { Empty, EmptyContent, EmptyHeader, EmptyTitle } from "@/components/optics/empty"
import { Loaded, PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { ActivitySection } from "@/components/person/activity-section"
import { EditProfile } from "@/components/person/edit-profile"
import { PinnedProjects } from "@/components/person/pinned"
import { Tile } from "@/components/ui-kit"
import { formatShort } from "@/lib/heat-map"
import { useApp } from "@/lib/store"
import { usePage } from "@/lib/use-page"

const roleLabels = { owner: "Owner", member: "Member", viewer: "Viewer", client: "Client" } as const

function Header({ d, refetch }: { d: PersonProfile; refetch: () => void }) {
  return (
    <PageHeader
      eyebrow={d.handle ? `@${d.handle}` : undefined}
      title={
        <span className="flex items-center gap-3">
          <Avatar descriptor={d.avatar} label={d.name} className="size-12 text-base" />
          <span className="min-w-0 truncate">{d.name}</span>
        </span>
      }
      description={d.bio || undefined}
      actions={
        d.self && (
          <>
            <PictureEditor
              path="/api/account/avatar"
              current={d.avatar}
              label={d.name}
              noun="avatar"
              onSaved={refetch}
              trigger={
                <Button type="button" variant="ghost">
                  <Camera aria-hidden /> Change avatar
                </Button>
              }
            />
            <EditProfile profile={d} onSaved={refetch} />
          </>
        )
      }
    />
  )
}

function Aside({ d }: { d: PersonProfile }) {
  return (
    <aside aria-label={`About ${d.name}`} className="grid content-start gap-4">
      {d.teams.length > 0 && (
        <Tile id="person-teams" title="Teams" meta={d.teams.length}>
          <ul className="grid gap-0.5">
            {d.teams.map((t) => (
              <li key={t.slug}>
                <Link to={`/t/${encodeURIComponent(t.slug)}`} className="hover:bg-accent focus-visible:bg-accent -mx-2 flex items-center gap-2.5 rounded-md px-2 py-1.5 outline-none">
                  <TeamIcon icon={t.icon} name={t.name} className="size-7 text-xs" />
                  <span className="min-w-0 flex-1 truncate text-sm font-medium">{t.name}</span>
                  <span className="text-muted-foreground text-xs">{roleLabels[t.role]}</span>
                </Link>
              </li>
            ))}
          </ul>
        </Tile>
      )}
      <ul className="text-muted-foreground grid gap-1.5 px-1 text-sm">
        {d.self && !d.handle && (
          <li className="flex items-center gap-2">
            <At aria-hidden className="size-4 shrink-0" />
            <Link to="/settings" className="text-primary underline-offset-4 hover:underline">
              Choose a handle
            </Link>
          </li>
        )}
        {d.joined && (
          <li className="flex items-center gap-2">
            <CalendarBlank aria-hidden className="size-4 shrink-0" /> Joined {formatShort(d.joined).replace(/^\w+, /, "")}
          </li>
        )}
        {d.email && (
          <li className="flex items-center gap-2">
            <Envelope aria-hidden className="size-4 shrink-0" />
            <span className="min-w-0 truncate">{d.email}</span>
          </li>
        )}
      </ul>
    </aside>
  )
}

/** `/u/:handle`: a person's page. `/u/me` is the viewer's own, redirected to their handle once they have one. */
export function PersonPageView() {
  const { handle = "" } = useParams()
  const own = useApp((s) => (s.session?.signedIn ? s.session.handle : undefined))
  const page = usePage<PersonProfile>(`/api/people/${encodeURIComponent(handle)}`, 0)

  if (handle.toLowerCase() === "me" && own) return <Navigate replace to={`/u/${encodeURIComponent(own)}`} />

  if (page.error?.status === 404 && !page.data) {
    return (
      <PageBody narrow>
        <Empty className="border">
          <EmptyHeader>
            <EmptyTitle>No one has the handle @{handle.replace(/^@/, "")}</EmptyTitle>
          </EmptyHeader>
          <EmptyContent>
            <Button render={<Link to="/" />} variant="outline">
              Back to conversations
            </Button>
          </EmptyContent>
        </Empty>
      </PageBody>
    )
  }

  return (
    <PageBody>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => (
          <>
            <Header d={d} refetch={page.refetch} />
            <div className="grid grid-cols-[minmax(0,1fr)] gap-4 @4xl/main:grid-cols-[minmax(0,1fr)_16rem]">
              <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-4">
                <PinnedProjects projects={d.pinned} />
                <ActivitySection key={d.handle || "me"} path={`/api/people/${encodeURIComponent(d.handle || "me")}/activity`} label={`Activity of ${d.name}`} />
              </div>
              <Aside d={d} />
            </div>
          </>
        )}
      </Loaded>
    </PageBody>
  )
}
