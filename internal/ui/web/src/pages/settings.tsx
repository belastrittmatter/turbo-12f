import { ArrowSquareOut, Eye, Hammer, UserPlus } from "@phosphor-icons/react"
import { useState, type ReactNode } from "react"
import { Link, useParams } from "react-router"

import type { SettingsPage } from "@/api/types"
import { BusyBanner, FailedBanner } from "@/components/banners"
import { Loaded, PageSkeleton } from "@/components/page"
import { ProjectPreferencesPanel } from "@/components/project-preferences"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { RequestFrame } from "@/components/request-frame"
import { CopyButton } from "@/components/ui-kit"
import { formatTime } from "@/lib/format"
import { useActions } from "@/lib/use-actions"
import { useRequestPage } from "@/lib/use-request"
import type { SettingsSection } from "@/lib/request-tabs"

function Fact({ label, children, copy }: { label: string; children: ReactNode; copy?: string }) {
  return (
    <div className="grid gap-0.5 py-3 sm:grid-cols-[12rem_minmax(0,1fr)] sm:gap-4">
      <dt className="text-muted-foreground text-sm">{label}</dt>
      <dd className="flex min-w-0 items-center gap-1 text-sm">
        <span className="min-w-0 break-words">{children}</span>
        {copy && <CopyButton text={copy} label={`Copy ${label.toLowerCase()}`} />}
      </dd>
    </div>
  )
}

const mono = (text: string) => (text ? <span className="font-mono text-[0.8125rem]">{text}</span> : <span className="text-muted-foreground">None</span>)

function ActionRow({ title, children, action }: { title: string; children: ReactNode; action?: ReactNode }) {
  return (
    <li className="flex flex-wrap items-center justify-between gap-x-8 gap-y-3 py-4">
      <div className="min-w-0 flex-1 basis-80">
        <p className="text-sm font-medium">{title}</p>
        <div className="text-muted-foreground mt-0.5 text-sm text-pretty">{children}</div>
      </div>
      {action}
    </li>
  )
}

export function SettingsTab() {
  const { id, detailed, page } = useRequestPage<SettingsPage>("settings")
  const { section } = useParams()
  const active: SettingsSection = section === "actions" || section === "preferences" ? section : "general"
  const { pending, run } = useActions(page.refetch)
  const [email, setEmail] = useState("")

  return (
    <RequestFrame id={id} page={page}>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          const working = d.busy || d.building
          return (
            <div className="mx-auto max-w-4xl space-y-6">
              {working && <BusyBanner>The factory is working on this. This page refreshes by itself.</BusyBanner>}
              <FailedBanner failed={d.failed} />

              {active === "general" && (
                <section aria-labelledby="facts-title">
                  <h2 id="facts-title" className="text-xl font-semibold">
                    About this conversation
                  </h2>
                  <dl className="mt-4 divide-y border-y">
                    <Fact label="Conversation id" copy={d.id}>
                      {mono(d.id)}
                    </Fact>
                    <Fact label="Project">{d.project ? mono(d.project) : mono("")}</Fact>
                    <Fact label="Opened by">{d.opener || <span className="text-muted-foreground">Unknown</span>}</Fact>
                    <Fact label="Created">{d.created > 0 ? formatTime(d.created) : <span className="text-muted-foreground">Unknown</span>}</Fact>
                    <Fact label="Repository" copy={d.repo || undefined}>
                      {mono(d.repo)}
                    </Fact>
                    <Fact label="State">
                      <Badge variant="secondary" className="capitalize">
                        {d.state}
                      </Badge>
                    </Fact>
                  </dl>
                  {d.project && (
                    <Link
                      to={`/p/${encodeURIComponent(d.project)}`}
                      className="text-foreground focus-visible:ring-ring/50 mt-4 inline-flex w-fit items-center gap-1.5 rounded text-sm underline underline-offset-4 outline-none focus-visible:ring-2"
                    >
                      <ArrowSquareOut className="size-4" aria-hidden /> Open {d.project} workspace
                    </Link>
                  )}
                </section>
              )}

              {active === "actions" && (
                <section aria-labelledby="actions-title">
                  <h2 id="actions-title" className="text-xl font-semibold">
                    Actions
                  </h2>
                  <p className="text-muted-foreground mt-1 text-sm">What you can do with the factory for this conversation. A button that is off says why.</p>
                  <ul className="mt-4 divide-y border-y">
                    <ActionRow
                      title="Build or rebuild"
                      action={
                        <Button disabled={!d.canBuild || pending || working} onClick={() => void run(`/api/c/${id}/build`, {}, "The build has started.")}>
                          <Hammer aria-hidden /> Build it
                        </Button>
                      }
                    >
                      {!d.bound
                        ? "Available once the plan is confirmed."
                        : working
                          ? "The factory is already working on this."
                          : d.canBuild
                            ? "Runs the whole build again from the plan."
                            : "Only the person who accepts this conversation, or an Operator, can start a build."}
                    </ActionRow>
                    <ActionRow
                      title="Preview"
                      action={
                        <Button variant="secondary" disabled={!d.canPreview || pending || d.preview.running} onClick={() => void run(`/api/c/${id}/preview`, {}, "The preview is starting.")}>
                          <Eye aria-hidden /> Start the preview
                        </Button>
                      }
                    >
                      {d.preview.running ? (
                        <>
                          Running at{" "}
                          <a className="text-foreground font-mono underline underline-offset-4" href={d.preview.url} target="_blank" rel="noopener noreferrer">
                            {d.preview.url}
                          </a>
                        </>
                      ) : d.preview.other ? (
                        `A preview of ${d.preview.other} holds the port; it serves one project at a time.`
                      ) : !d.bound ? (
                        "Available once the plan is confirmed."
                      ) : d.preview.failed ? (
                        `The last preview did not start: ${d.preview.failed}`
                      ) : (
                        "Starts the project on this machine so you can try it."
                      )}
                    </ActionRow>
                    <li className="space-y-3 py-4">
                      <div>
                        <p className="text-sm font-medium">Testers</p>
                        <p className="text-muted-foreground mt-0.5 text-sm">
                          {d.canInviteTesters ? "A tester sees only the bug bash page, until the conversation is released." : "Only the person who accepts this conversation can invite testers."}
                        </p>
                      </div>
                      {d.testers.length > 0 && (
                        <ul className="flex flex-wrap gap-2" aria-label="Current testers">
                          {d.testers.map((t) => (
                            <li key={t}>
                              <Badge variant="secondary" className="h-6 px-2.5 text-xs">
                                {t}
                              </Badge>
                            </li>
                          ))}
                        </ul>
                      )}
                      <form
                        className="flex flex-col gap-3 sm:flex-row sm:items-end"
                        onSubmit={(e) => {
                          e.preventDefault()
                          void run(`/api/c/${id}/bugbash/invite`, { email: email.trim() }, "The invitation is sent.").then((ok) => ok && setEmail(""))
                        }}
                      >
                        <div className="grid flex-1 gap-1.5 sm:max-w-sm">
                          <Label htmlFor="tester-email">Email</Label>
                          <Input id="tester-email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} required disabled={!d.canInviteTesters} autoComplete="off" />
                        </div>
                        <Button type="submit" disabled={!d.canInviteTesters || pending}>
                          <UserPlus aria-hidden /> Invite to test
                        </Button>
                      </form>
                    </li>
                  </ul>
                </section>
              )}

              {active === "preferences" &&
                (d.project ? (
                  <section aria-labelledby="preferences-title">
                    <div className="mb-5 flex flex-wrap items-baseline justify-between gap-x-6 gap-y-1">
                      <h2 id="preferences-title" className="text-xl font-semibold">
                        Preferences for {d.project}
                      </h2>
                      <Link
                        to={`/p/${encodeURIComponent(d.project)}/settings${detailed ? "?view=detailed" : ""}`}
                        className="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 inline-flex shrink-0 items-center gap-1 rounded text-sm underline-offset-4 outline-none hover:underline focus-visible:ring-2"
                      >
                        <ArrowSquareOut className="size-4" aria-hidden /> Open full page
                      </Link>
                    </div>
                    <ProjectPreferencesPanel key={d.project} project={d.project} detailed={detailed} embedded />
                  </section>
                ) : (
                  <section aria-labelledby="preferences-title">
                    <h2 id="preferences-title" className="text-xl font-semibold">
                      Preferences
                    </h2>
                    <p className="text-muted-foreground mt-2 text-sm">Project preferences appear here once this conversation is bound to a project.</p>
                  </section>
                ))}
            </div>
          )
        }}
      </Loaded>
    </RequestFrame>
  )
}
