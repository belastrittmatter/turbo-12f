import { ArrowLeft, ArrowRight, CheckCircle, DeviceMobile, DeviceTablet, HandPalm, Images, Laptop, Pause, Rocket, ShieldCheck, Warning, XCircle } from "@phosphor-icons/react"
import { useMemo, useState } from "react"

import type { BugbashPage, FocusItem, GateInfo, ReleasePage, ReviewBrief } from "@/api/types"
import { BusyBanner, FailedBanner, Notice } from "@/components/banners"
import { Confirm } from "@/components/confirm"
import { Loaded, PageSkeleton } from "@/components/page"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Dialog, DialogDescription, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { RequestFrame } from "@/components/request-frame"
import { BugbashSection } from "@/pages/bugbash"
import { ChecksSection } from "@/pages/acceptance"
import { QualitySection } from "@/pages/quality"
import { ReportSection } from "@/pages/report"
import { toneClasses } from "@/components/status"
import { Chips, StatTile, Tile } from "@/components/ui-kit"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { formatNumber, formatPercent } from "@/lib/format"
import { stat } from "@/lib/tips"
import { apiPath, type SignoffSection } from "@/lib/request-tabs"
import { useApp } from "@/lib/store"
import { useActions, type RunAction } from "@/lib/use-actions"
import { usePage } from "@/lib/use-page"
import { useRequestPage, useSection } from "@/lib/use-request"
import { cn } from "@/lib/utils"

const tips = {
  gate: "The last checks before a release. Green means everything passes; red lists what is still missing.",
  review: "Outcomes, agent authorship, automated verification gates, and bounded items needing human judgment.",
  gallery: "Before and after pictures of every screen this conversation changed. Filter by device and click one to compare.",
  yourpart: "What you can do about this conversation: sign off, hold it back or release it.",
  needsok: "Parts that wait for a person before they join the test site, because they touch sign-in, data, licences or delivery.",
}

type Pair = ReleasePage["pairs"][number]
type Device = "all" | "phone" | "tablet" | "desktop" | "other"

const deviceOf = (p: Pair): Exclude<Device, "all"> => (p.width <= 0 ? "other" : p.width <= 600 ? "phone" : p.width <= 1024 ? "tablet" : "desktop")
const deviceLabel: Record<Exclude<Device, "all">, string> = { phone: "Phone", tablet: "Tablet", desktop: "Desktop", other: "Other" }
const DeviceGlyph = { phone: DeviceMobile, tablet: DeviceTablet, desktop: Laptop, other: Images }
const evidence = (id: string, name: string) => `/api/c/${id}/evidence/${encodeURIComponent(name)}`

function FocusList({ heading, empty, items, total }: { heading: string; empty: string; items: FocusItem[]; total: number }) {
  return (
    <div className="space-y-2 rounded-lg border p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-medium">{heading}</h3>
        <span className="text-muted-foreground text-xs tabular-nums">
          {total > items.length ? `Showing ${formatNumber(items.length)} of ${formatNumber(total)}` : formatNumber(total)}
        </span>
      </div>
      {items.length === 0 ? (
        <p className="text-muted-foreground text-sm">{empty}</p>
      ) : (
        <ul className="divide-y text-sm">
          {items.map((item, idx) => (
            <li key={`${item.rule}-${idx}`} className="space-y-1 py-2 first:pt-0 last:pb-0">
              <div className="flex flex-wrap items-center gap-1.5">
                <Badge variant={item.severity === "blocking" ? "destructive" : "secondary"}>{item.severity}</Badge>
                <span className="font-medium text-pretty">{item.title}</span>
                {item.count > 1 && <span className="text-muted-foreground text-xs">({formatNumber(item.count)}x across {item.lanes?.join(", ")})</span>}
                {item.manifesto?.map((m) => (
                  <Badge key={m} variant="outline" className="font-mono text-[0.6875rem]">{m}</Badge>
                ))}
              </div>
              {item.detail && <p className="text-muted-foreground text-xs text-pretty">{item.detail}</p>}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

function ReviewBriefCard({ review }: { review: ReviewBrief }) {
  const o = review.outcomes
  const slopGate = review.gates.find((g) => g.name === "Slop Catcher")
  const slopIncomplete = slopGate && (slopGate.status === "unrun" || slopGate.status === "incomplete" || slopGate.status === "failed")
  const slopEmpty = slopIncomplete ? `Not clean-verified: ${slopGate.detail}.` : "0 findings."
  return (
    <Tile id="review-brief" title="Release summary and human review focus" info={tips.review} className="gap-4">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-5">
        <StatTile compact label="Criteria shipped" info={stat["Criteria shipped"]} value={o.criteriaMet} hint={`of ${formatNumber(o.criteriaTotal)} planned (${formatNumber(o.tasksReady)}/${formatNumber(o.tasksTotal)} parts)`} />
        <StatTile compact label="Catch rate" info={stat["Catch rate"]} text={o.catchRate === null ? "n/a" : formatPercent(o.catchRate)} hint={`${formatNumber(o.foundDefects)} caught, ${formatNumber(o.escapedDefects)} escaped`} />
        <StatTile compact label="Questions after confirm" info={stat["Questions after confirm"]} value={o.questions} hint={`${formatNumber(o.pendingOks)} pending OK, ${formatNumber(o.extraTries)} extra tries`} />
        <StatTile compact label="Advisory slop" info={stat["Advisory slop"]} text={o.advisorySlopCount === 0 && !slopIncomplete ? "0 findings" : formatNumber(o.advisorySlopCount)} hint={slopIncomplete ? slopGate?.detail : "deduplicated open findings"} />
        <StatTile compact label="Chosen defaults" info="Defaults selected by the factory that can still be changed later." value={o.decidedForYou} hint="changeable decided-for-you options" />
      </div>

      <div className="space-y-2 rounded-lg border p-3">
        <p className="text-sm font-medium">AI authorship and automated gates</p>
        <p className="text-muted-foreground text-sm text-pretty">{review.authorship}</p>
        <ul className="grid gap-2 pt-1 sm:grid-cols-2 lg:grid-cols-3">
          {review.gates.map((g) => (
            <li key={g.name} className="flex items-center justify-between gap-2 rounded-md border px-3 py-2 text-xs">
              <span className="font-medium">{g.name}</span>
              <Badge variant={g.status === "passed" ? "secondary" : g.status === "unrun" || g.status === "incomplete" ? "outline" : "destructive"}>{g.status}</Badge>
            </li>
          ))}
        </ul>
      </div>

      {(review.warnings.length > 0 || review.proposalErrors.length > 0) && (
        <Alert variant="destructive">
          <Warning aria-hidden />
          <AlertTitle>Unchecked passes or guardrail record warnings</AlertTitle>
          <AlertDescription>
            <ul className="list-disc space-y-1 pl-4 text-xs">
              {review.warnings.map((w) => <li key={`w-${w}`}>{w}</li>)}
              {review.proposalErrors.map((e) => <li key={`e-${e}`}>{e}</li>)}
            </ul>
          </AlertDescription>
        </Alert>
      )}

      <div className="grid gap-3 lg:grid-cols-3">
        <FocusList heading="Plan and design choices" empty="None: no open choice overrides." items={review.focus.decisions} total={review.focus.decisionsTotal} />
        <FocusList heading="Risky or novel changes" empty="None raised by security, policy, or screen checks." items={review.focus.risks} total={review.focus.risksTotal} />
        <FocusList heading="Advisory slop findings" empty={slopEmpty} items={review.focus.slop} total={review.focus.slopTotal} />
      </div>
    </Tile>
  )
}

function GateCard({ g, detailed }: { g: GateInfo; detailed: boolean }) {
  const tone = g.green ? toneClasses.success : toneClasses.danger
  return (
    <Tile id="gate" title="Release gate" info={tips.gate} className={cn("gap-4", tone.card)}>
      <div className="grid gap-6 xl:grid-cols-2">
        <div className="space-y-4">
          <div className="flex items-center gap-3">
            <span className={cn("grid size-10 place-items-center rounded-full", tone.chip)}>{g.green ? <ShieldCheck className="size-5" weight="fill" aria-hidden /> : <Warning className="size-5" weight="fill" aria-hidden />}</span>
            <div>
              <p className="font-serif text-2xl leading-tight tracking-tight">{g.green ? "Green: ready to release" : "Red: not ready to release"}</p>
              <p className="text-muted-foreground text-sm">{g.green ? "Every check passes." : "Something blocks the release."}</p>
            </div>
          </div>
          {g.reasons.length > 0 && (
            <ul className="divide-y rounded-lg border" aria-label="Reasons">
              {g.reasons.map((r) => (
                <li key={r} className="flex items-start gap-3 px-4 py-2.5 text-sm">
                  <HandPalm className="mt-0.5 size-4 shrink-0 text-amber-600" weight="fill" aria-hidden />
                  <span className="min-w-0 flex-1 text-pretty">
                    <span className="text-muted-foreground">Not yet: </span>
                    {r}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </div>
        <div className="space-y-4">
          {g.requests.length > 0 && (
            <ul className="rounded-lg border px-4 text-sm" aria-label="Conversations in this release">
              {g.requests.map((r) => (
                <li key={r.request} className="flex flex-wrap justify-between gap-2 border-b py-2.5 last:border-0">
                  <span className="font-mono text-xs">{r.request}</span>
                  <span className="text-muted-foreground">{r.standing}</span>
                </li>
              ))}
            </ul>
          )}
          {detailed && g.checks.length > 0 && (
            <table className="w-full rounded-lg border text-sm">
              <caption className="sr-only">Release checks</caption>
              <tbody>
                {g.checks.map((c) => (
                  <tr key={c.name} className="border-b last:border-0">
                    <th scope="row" className="px-4 py-2 text-left font-normal">{c.name}</th>
                    <td className="px-4 py-2 text-right">
                      <span className="inline-flex items-center gap-1.5">
                        {c.verdict.toLowerCase() === "pass" ? <CheckCircle className="size-4 text-emerald-600" weight="fill" aria-hidden /> : <XCircle className="text-danger size-4" weight="fill" aria-hidden />}
                        {c.verdict}
                      </span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          {detailed && (
            <p className="text-muted-foreground text-xs">
              Staging tree <code className="font-mono">{g.tree}</code>
            </p>
          )}
          {g.production && <p className="text-muted-foreground text-xs">Production: {g.production}.</p>}
        </div>
      </div>
    </Tile>
  )
}

function Viewer({ id, pairs, index, setIndex }: { id: string; pairs: Pair[]; index: number | null; setIndex: (i: number | null) => void }) {
  const [mode, setMode] = useState<"before" | "after" | "side" | "slide">("side")
  const [slide, setSlide] = useState(50)
  const p = index === null ? null : pairs[index]
  const before = p ? evidence(id, p.before) : ""
  const after = p ? evidence(id, p.after) : ""
  return (
    <Dialog open={p !== null} onOpenChange={(o) => !o && setIndex(null)}>
      <DialogPopup className="sm:max-w-6xl" containerClassName="gap-3 pb-5 sm:max-w-6xl">
        <DialogHeader>
          <DialogTitle className="pr-8">{p?.what}</DialogTitle>
          <DialogDescription className="sr-only">Compare the screen before and after</DialogDescription>
        </DialogHeader>
        {p && index !== null && (
          <>
            <div className="flex flex-wrap items-center gap-2">
              <Chips label="View" value={mode} onChange={setMode} options={[{ value: "before", label: "Before" }, { value: "after", label: "After" }, { value: "side", label: "Side by side" }, { value: "slide", label: "Slider" }]} />
              <div className="ml-auto flex items-center gap-1">
                <Button variant="outline" size="icon" aria-label="Previous screen" disabled={index === 0} onClick={() => setIndex(index - 1)}>
                  <ArrowLeft aria-hidden />
                </Button>
                <span className="text-muted-foreground px-2 text-xs tabular-nums">
                  {index + 1} / {pairs.length}
                </span>
                <Button variant="outline" size="icon" aria-label="Next screen" disabled={index === pairs.length - 1} onClick={() => setIndex(index + 1)}>
                  <ArrowRight aria-hidden />
                </Button>
              </div>
            </div>
            <div className="bg-muted max-h-[68dvh] overflow-auto rounded-lg border p-2">
              {mode === "side" ? (
                <div className="grid gap-3 sm:grid-cols-2">
                  <figure>
                    <figcaption className="text-muted-foreground mb-1 text-xs font-medium uppercase">Before</figcaption>
                    <img src={before} alt={`${p.what} before`} className="mx-auto max-h-[60dvh] w-auto max-w-full rounded border bg-white object-contain" />
                  </figure>
                  <figure>
                    <figcaption className="text-muted-foreground mb-1 text-xs font-medium uppercase">After</figcaption>
                    <img src={after} alt={`${p.what} after`} className="mx-auto max-h-[60dvh] w-auto max-w-full rounded border bg-white object-contain" />
                  </figure>
                </div>
              ) : mode === "slide" ? (
                <div>
                  <div className="relative mx-auto w-fit max-w-full">
                    <img src={after} alt={`${p.what} after`} className="block max-h-[58dvh] w-auto max-w-full rounded border bg-white" />
                    <img src={before} alt={`${p.what} before`} className="absolute inset-0 block size-full rounded border bg-white object-fill" style={{ clipPath: `inset(0 ${100 - slide}% 0 0)` }} />
                  </div>
                  <label className="mt-3 flex items-center gap-3 text-xs">
                    <span>Before</span>
                    <input type="range" min={0} max={100} value={slide} onChange={(e) => setSlide(Number(e.target.value))} aria-label="Reveal before and after" className="flex-1" />
                    <span>After</span>
                  </label>
                </div>
              ) : (
                <img src={mode === "before" ? before : after} alt={`${p.what} ${mode}`} className="mx-auto max-h-[62dvh] w-auto max-w-full rounded border bg-white object-contain" />
              )}
            </div>
          </>
        )}
      </DialogPopup>
    </Dialog>
  )
}

function Shot({ src, label, alt, onOpen }: { src: string; label: string; alt: string; onOpen: () => void }) {
  return (
    <div className="min-w-0">
      <p className="text-muted-foreground mb-1 text-xs font-medium tracking-wide uppercase">{label}</p>
      <button type="button" onClick={onOpen} aria-label={`Open viewer: ${alt}`} className="bg-muted focus-visible:ring-ring/50 block aspect-[4/3] w-full cursor-zoom-in overflow-hidden rounded-lg border outline-none focus-visible:ring-2">
        <img src={src} alt={alt} loading="lazy" className="size-full object-contain" />
      </button>
    </div>
  )
}

const allScreens = "__all__"

function Gallery({ id, pairs, detailed }: { id: string; pairs: Pair[]; detailed: boolean }) {
  const [device, setDevice] = useState<Device>("all")
  const [screen, setScreen] = useState(allScreens)
  const [open, setOpen] = useState<number | null>(null)

  const counts = useMemo(() => {
    const c: Record<Device, number> = { all: pairs.length, phone: 0, tablet: 0, desktop: 0, other: 0 }
    for (const p of pairs) c[deviceOf(p)]++
    return c
  }, [pairs])
  const screens = useMemo(() => [...new Set(pairs.map((p) => p.screen || p.what))].sort(), [pairs])
  const screenItems = [{ value: allScreens, label: "All screens" }, ...screens.map((s) => ({ value: s, label: s }))]
  const shown = pairs.filter((p) => (device === "all" || deviceOf(p) === device) && (screen === allScreens || (p.screen || p.what) === screen))
  const groups = [...Map.groupBy(shown, (p) => p.screen || p.what).entries()]
  const options = (["all", "phone", "tablet", "desktop", "other"] as Device[]).filter((d) => d === "all" || counts[d] > 0).map((d) => ({ value: d, label: d === "all" ? "All devices" : deviceLabel[d], count: counts[d] }))

  return (
    <Tile id="gallery" info={tips.gallery} title="Screens this conversation changed" icon={<Images aria-hidden />}>
      <div className="flex flex-wrap items-center gap-3">
        <Chips label="Device" value={device} onChange={setDevice} options={options} />
        <Select value={screen} onValueChange={(v) => setScreen(String(v))} items={screenItems}>
          <SelectTrigger aria-label="Screen" className="w-full sm:w-56">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {screenItems.map((i) => (
              <SelectItem key={i.value} value={i.value}>
                {i.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      {shown.length === 0 && <p className="text-muted-foreground py-6 text-center text-sm">No screens match.</p>}
      <div className="space-y-6">
        {groups.map(([name, list]) => (
          <section key={name} aria-label={name}>
            <h3 className="mb-2 flex items-center gap-2 text-sm font-semibold">
              <span className="font-mono">{name}</span>
              <span className="text-muted-foreground text-xs font-normal tabular-nums">{formatNumber(list.length)}</span>
            </h3>
            <ul className="grid gap-4 [grid-template-columns:repeat(auto-fill,minmax(22rem,1fr))]">
              {list.map((p) => {
                const i = pairs.indexOf(p)
                const d = deviceOf(p)
                const Glyph = DeviceGlyph[d]
                return (
                  <li key={`${p.before}-${p.after}`} className="bg-background rounded-xl border p-3">
                    <p className="mb-2 flex flex-wrap items-center gap-2 text-sm">
                      <Glyph className="size-4" aria-hidden />
                      <span className="font-medium">{p.width > 0 ? `${formatNumber(p.width)} × ${formatNumber(p.height)}` : deviceLabel[d]}</span>
                      {!p.predicted && <Badge variant="outline">not in the plan</Badge>}
                    </p>
                    <div className="grid grid-cols-2 gap-3">
                      <Shot src={evidence(id, p.before)} label="Before" alt={`${p.what} before`} onOpen={() => setOpen(i)} />
                      <Shot src={evidence(id, p.after)} label="After" alt={`${p.what} after`} onOpen={() => setOpen(i)} />
                    </div>
                    {detailed && (
                      <p className="text-muted-foreground mt-2 font-mono text-[0.6875rem] break-all">
                        {p.before}
                        <br />
                        {p.after}
                      </p>
                    )}
                  </li>
                )
              })}
            </ul>
          </section>
        ))}
      </div>
      <Viewer id={id} pairs={pairs} index={open} setIndex={setOpen} />
    </Tile>
  )
}

function YourPart({ d, id, pending, run }: { d: ReleasePage; id: string; pending: boolean; run: RunAction }) {
  return (
    <Tile id="your-part" info={tips.yourpart} title="Your part" className="gap-4">
      {d.standing && (
        <p className="text-sm">
          This conversation: <strong className="font-semibold">{d.standing}</strong>.
        </p>
      )}
      <div className="grid gap-2">
        {d.canSignOff && (
          <Button size="lg" disabled={pending} onClick={() => void run(`/api/c/${id}/signoff`, {}, "Signed off.")}>
            <CheckCircle aria-hidden /> I tried it on the test site: sign off
          </Button>
        )}
        {d.canRelease && (
          <Confirm
            trigger={
              <Button variant="success" size="lg" disabled={pending}>
                <Rocket aria-hidden /> Release to everyone
              </Button>
            }
            title="Release to everyone?"
            description="This puts the conversation on the live site for everyone. It cannot be undone from this page."
            confirmLabel="Release to everyone"
            destructive
            onConfirm={() => run(`/api/c/${id}/merge`, {}, "Released.")}
          />
        )}
        {d.canHold && (
          <Confirm
            trigger={
              <Button variant="outline" size="lg" disabled={pending}>
                <Pause aria-hidden /> Hold back
              </Button>
            }
            title="Hold this conversation back?"
            description="It stays out of the release until it is looked at again."
            confirmLabel="Hold back"
            destructive
            field={{ label: "Hold it back because", hint: "The reason is saved with the conversation." }}
            onConfirm={(why) => run(`/api/c/${id}/hold`, { why }, "Held back.")}
          />
        )}
        {!d.canSignOff && !d.canRelease && !d.canHold && <p className="text-muted-foreground text-sm">Nothing for you to do here right now.</p>}
      </div>
    </Tile>
  )
}

const sections: readonly SignoffSection[] = ["gate", "report", "checks", "bugbash", "quality"]

export function SignoffTab() {
  const { id, detailed, page } = useRequestPage<ReleasePage>("release")
  const bugbash = usePage<BugbashPage>(apiPath(id, "bugbash", detailed), 5000)
  const { pending, run } = useActions(page.refetch)
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const [requested, setSection] = useSection<SignoffSection>("gate", sections)
  const section = requested === "quality" && !operator ? "gate" : requested
  const bb = bugbash.data
  const tried = bb ? bb.steps.filter((s) => s.result !== "").length : 0
  const bugbashLabel = bb && !bb.notYet && bb.steps.length > 0 ? `Bug bash ${formatNumber(tried)}/${formatNumber(bb.steps.length)}` : "Bug bash"
  const options: { value: SignoffSection; label: string }[] = [
    { value: "gate", label: "Gate and screens" },
    { value: "report", label: "Report" },
    { value: "checks", label: "Checks" },
    { value: "bugbash", label: bugbashLabel },
    ...(operator ? [{ value: "quality" as const, label: "Quality" }] : []),
  ]

  return (
    <RequestFrame id={id} page={page}>
      <div className="space-y-4">
        <Chips label="Sign-off section" value={section} onChange={setSection} options={options} />
        {section === "bugbash" ? (
          <BugbashSection id={id} detailed={detailed} page={bugbash} />
        ) : section === "report" ? (
          <ReportSection id={id} detailed={detailed} />
        ) : section === "checks" ? (
          <ChecksSection id={id} detailed={detailed} />
        ) : section === "quality" ? (
          <QualitySection id={id} detailed={detailed} />
        ) : (
          <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
            {(d) => (
              <div>
                {d.busy && <BusyBanner>The factory is working on this. This page refreshes by itself.</BusyBanner>}
                <FailedBanner failed={d.failed} />
                {d.delivered && <Notice tone="success">{d.delivered}</Notice>}
                {d.notYet || !d.gateInfo ? (
                  <div className="space-y-4">
                    <Empty className="border">
                      <EmptyHeader>
                        <EmptyMedia variant="icon">
                          <Rocket />
                        </EmptyMedia>
                        <EmptyTitle>Nothing to release yet</EmptyTitle>
                        <EmptyDescription>{d.notYet}</EmptyDescription>
                      </EmptyHeader>
                    </Empty>
                    {d.review && <ReviewBriefCard review={d.review} />}
                  </div>
                ) : (
                  <div className="space-y-4">
                    {d.review && <ReviewBriefCard review={d.review} />}
                    <GateCard g={d.gateInfo} detailed={detailed} />
                    {(d.access.acceptor || d.needsOk.length > 0) && (
                      <div className={cn("grid items-start gap-4", d.access.acceptor && d.needsOk.length > 0 && "xl:grid-cols-2")}>
                        {d.access.acceptor && <YourPart d={d} id={id} pending={pending} run={run} />}
                        {d.needsOk.length > 0 && (
                          <Tile id="needsok" info={tips.needsok} title="Needs your OK" icon={<HandPalm aria-hidden />}>
                            <ul className="grid gap-3 [grid-template-columns:repeat(auto-fill,minmax(16rem,1fr))]">
                              {d.needsOk.map((t) => (
                                <li key={t.lane} className="flex flex-col justify-between gap-3 rounded-lg border border-amber-500/40 p-3">
                                  <div>
                                    <p className="text-sm font-medium text-balance">{t.title}</p>
                                    <p className="text-muted-foreground mt-1 font-mono text-[0.6875rem]">{t.lane}</p>
                                  </div>
                                  {d.access.acceptor && (
                                    <Button variant="secondary" className="w-fit" disabled={pending} onClick={() => void run(`/api/c/${id}/approve`, { lane: t.lane }, "Approved.")}>
                                      OK, go ahead
                                    </Button>
                                  )}
                                </li>
                              ))}
                            </ul>
                          </Tile>
                        )}
                      </div>
                    )}
                    {d.pairs.length > 0 && <Gallery id={id} pairs={d.pairs} detailed={detailed} />}
                  </div>
                )}
              </div>
            )}
          </Loaded>
        )}
      </div>
    </RequestFrame>
  )
}
