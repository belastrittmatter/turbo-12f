import { Camera, CalendarBlank, Envelope } from "@phosphor-icons/react"
import { Link, Navigate, useParams } from "react-router"

import type { PersonProfile } from "@/api/types"
import { PictureEditor } from "@/components/account/avatar-editor"
import { Avatar, TeamIcon } from "@/components/avatar"
import { Button } from "@/components/optics/button"
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/optics/empty"
import { Loaded, PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { ActivitySection } from "@/components/person/activity-section"
import { EditProfile } from "@/components/person/edit-profile"
import { PinnedProjects } from "@/components/person/pinned"
import { formatShort } from "@/lib/heat-map"
import { useApp } from "@/lib/store"
import { usePage } from "@/lib/use-page"

const roleLabels = { owner: "Owner", member: "Member", viewer: "Viewer", client: "Client" } as const

function Header({ d, refetch }: { d: PersonProfile; refetch: () => void }) {
  return (
    <PageHeader
      eyebrow={d.handle ? `@${d.handle}` : "No handle yet"}
      title={
        <span className="flex items-center gap-3">
          <Avatar descriptor={d.avatar} label={d.name} className="size-12 text-base" />
          <span className="min-w-0 truncate">{d.name}</span>
        </span>
      }
      description={d.bio || (d.self ? "You have not written a bio yet." : undefined)}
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
    <aside aria-label={`About ${d.name}`} className="grid content-start gap-6">
      {d.self && !d.handle && (
        <p className="text-sm text-pretty">
          Claim a handle to share this page.{" "}
          <Link to="/settings" className="text-primary underline underline-offset-4">
            Choose a handle
          </Link>
        </p>
      )}
      <section aria-label="Teams">
        <h2 className="text-base font-semibold">Teams</h2>
        {d.teams.length === 0 ? (
          <p className="text-muted-foreground mt-1 text-sm">{d.self ? "You are not on a team yet." : "No teams you can see."}</p>
        ) : (
          <ul className="mt-2 grid gap-1">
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
        )}
      </section>
      <ul className="text-muted-foreground grid gap-1.5 text-sm">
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
            <EmptyDescription>Check the spelling, or find the person from a team's people.</EmptyDescription>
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
            <div className="grid grid-cols-[minmax(0,1fr)] gap-8 lg:grid-cols-[minmax(0,1fr)_16rem]">
              <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-8">
                <PinnedProjects projects={d.pinned} self={d.self} />
                <ActivitySection
                  key={d.handle || "me"}
                  path={`/api/people/${encodeURIComponent(d.handle || "me")}/activity`}
                  label={`Activity of ${d.name}`}
                  emptyFeed={d.self ? "Your work shows up here: conversations you start, questions you answer, plans you confirm." : `Nothing from ${d.name} in the projects you can see.`}
                />
              </div>
              <Aside d={d} />
            </div>
          </>
        )}
      </Loaded>
    </PageBody>
  )
}
