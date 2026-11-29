import { ArrowSquareOut, Eye, GearSix, Hammer, UserPlus } from "@phosphor-icons/react"
import { useState } from "react"
import { Link, useParams } from "react-router"

import type { SettingsPage } from "@/api/types"
import { BusyBanner, FailedBanner } from "@/components/banners"
import { Loaded, PageSkeleton } from "@/components/page"
import { ProductPreferencesPanel } from "@/components/product-preferences"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { RequestFrame } from "@/components/request-frame"
import { BentoGrid, CopyButton, Tile } from "@/components/ui-kit"
import { formatTime } from "@/lib/format"
import { useActions } from "@/lib/use-actions"
import { useRequestPage } from "@/lib/use-request"
import type { SettingsSection } from "@/lib/request-tabs"

const tips = {
  facts: "Basic facts about this conversation.",
  actions: "Things you can do with the factory for this conversation. A button that is off says why.",
  preferences: "Staging settings the factory follows for this product. Only an Operator can change them.",
}

function Fact({ label, value, mono = true, copy }: { label: string; value: string; mono?: boolean; copy?: string }) {
  return (
    <div className="flex items-center justify-between gap-3 border-b py-2.5 text-sm last:border-0">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="flex min-w-0 items-center gap-1">
        <span className={mono ? "truncate font-mono text-[0.8125rem]" : "truncate"}>{value || "–"}</span>
        {copy && <CopyButton text={copy} label={`Copy ${label.toLowerCase()}`} />}
      </dd>
    </div>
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
            <div className="space-y-6">
              {working && <BusyBanner>The factory is working on this. This page refreshes by itself.</BusyBanner>}
              <FailedBanner failed={d.failed} />
              <BentoGrid>
                {active === "general" && (
                <Tile id="facts" info={tips.facts} title="About this conversation" className="md:col-span-6 xl:col-span-12">
                  <dl>
                    <Fact label="Conversation id" value={d.id} copy={d.id} />
                    <Fact label="Product" value={d.product} />
                    <Fact label="Opened by" value={d.opener} mono={false} />
                    <Fact label="Created" value={d.created > 0 ? formatTime(d.created) : ""} mono={false} />
                    <Fact label="Repository" value={d.repo} copy={d.repo || undefined} />
                    <div className="flex items-center justify-between gap-3 py-2.5 text-sm">
                      <dt className="text-muted-foreground">State</dt>
                      <dd>
                        <Badge variant="secondary" className="capitalize">{d.state}</Badge>
                      </dd>
                    </div>
                  </dl>
                  {d.product && (
                    <Link to={`/p/${encodeURIComponent(d.product)}`} className="text-muted-foreground hover:text-foreground inline-flex w-fit items-center gap-1.5 rounded text-sm underline-offset-4 outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring/50">
                      <ArrowSquareOut className="size-4" aria-hidden /> Open {d.product} workspace
                    </Link>
                  )}
                </Tile>
                )}

                {active === "actions" && (
                <Tile id="actions" info={tips.actions} title="Actions" className="md:col-span-6 xl:col-span-12">
                  <ul className="divide-y">
                    <li className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-0">
                      <div className="min-w-0">
                        <p className="text-sm font-medium">Build or rebuild</p>
                        <p className="text-muted-foreground text-sm">{!d.bound ? "Available once the plan is confirmed." : working ? "The factory is already working on this." : d.canBuild ? "Runs the whole build again from the plan." : "Only the person who accepts this conversation, or an Operator, can start a build."}</p>
                      </div>
                      <Button disabled={!d.canBuild || pending || working} onClick={() => void run(`/api/c/${id}/build`, {}, "The build has started.")}>
                        <Hammer aria-hidden /> Build it
                      </Button>
                    </li>
                    <li className="flex flex-wrap items-center justify-between gap-3 py-3">
                      <div className="min-w-0">
                        <p className="text-sm font-medium">Preview</p>
                        <p className="text-muted-foreground text-sm">
                          {d.preview.running ? (
                            <>
                              Running at{" "}
                              <a className="font-mono underline underline-offset-4" href={d.preview.url} target="_blank" rel="noopener noreferrer">
                                {d.preview.url}
                              </a>
                            </>
                          ) : d.preview.other ? (
                            `A preview of ${d.preview.other} holds the port; it serves one product at a time.`
                          ) : !d.bound ? (
                            "Available once the plan is confirmed."
                          ) : d.preview.failed ? (
                            `The last preview did not start: ${d.preview.failed}`
                          ) : (
                            "Starts the product on this machine so you can try it."
                          )}
                        </p>
                      </div>
                      <Button variant="secondary" disabled={!d.canPreview || pending || d.preview.running} onClick={() => void run(`/api/c/${id}/preview`, {}, "The preview is starting.")}>
                        <Eye aria-hidden /> Open the blog
                      </Button>
                    </li>
                    <li className="space-y-3 py-3 last:pb-0">
                      <div>
                        <p className="text-sm font-medium">Testers</p>
                        <p className="text-muted-foreground text-sm">{d.canInviteTesters ? "A tester sees only the bug bash page, until the conversation is released." : "Only the person who accepts this conversation can invite testers."}</p>
                      </div>
                      {d.testers.length > 0 && (
                        <ul className="flex flex-wrap gap-2" aria-label="Current testers">
                          {d.testers.map((t) => (
                            <li key={t}>
                              <Badge variant="secondary" className="h-6 px-2.5 text-xs">{t}</Badge>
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
                        <div className="grid flex-1 gap-1.5">
                          <Label htmlFor="tester-email">Email</Label>
                          <Input id="tester-email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} required disabled={!d.canInviteTesters} autoComplete="off" />
                        </div>
                        <Button type="submit" disabled={!d.canInviteTesters || pending}>
                          <UserPlus aria-hidden /> Invite to test
                        </Button>
                      </form>
                    </li>
                  </ul>
                </Tile>
                )}
              </BentoGrid>
              {active === "preferences" && (d.product ? (
                <Tile
                  id="product-preferences"
                  info={tips.preferences}
                  title={`Preferences for ${d.product}`}
                  icon={<GearSix aria-hidden />}
                  action={
                    <Link
                      to={`/p/${encodeURIComponent(d.product)}/settings${detailed ? "?view=detailed" : ""}`}
                      className="text-muted-foreground hover:text-foreground inline-flex shrink-0 items-center gap-1 rounded text-xs underline-offset-4 outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring/50"
                    >
                      <ArrowSquareOut className="size-3.5" aria-hidden /> Open full page
                    </Link>
                  }
                >
                  <ProductPreferencesPanel key={d.product} product={d.product} detailed={detailed} embedded />
                </Tile>
              ) : (
                <Tile id="product-preferences" info={tips.preferences} title="Product preferences" icon={<GearSix aria-hidden />}>
                  <p className="text-muted-foreground text-sm">
                    Product preferences appear here once this conversation is bound to a product.
                  </p>
                </Tile>
              ))}
            </div>
          )
        }}
      </Loaded>
    </RequestFrame>
  )
}
