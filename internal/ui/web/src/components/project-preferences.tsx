import { FloppyDisk, Lock, ShieldWarning } from "@phosphor-icons/react"
import { useState } from "react"

import type { PrefField, PrefsPage } from "@/api/types"
import { BusyBanner, FailedBanner, Notice } from "@/components/banners"
import { Confirm } from "@/components/confirm"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { Loaded, PageSkeleton, Section } from "@/components/page"
import { InfoTip } from "@/components/ui-kit"
import { formatReasoning } from "@/lib/reasoning"
import { useApp } from "@/lib/store"
import { useActions, type RunAction } from "@/lib/use-actions"
import { usePage } from "@/lib/use-page"

function unquote(v: string): string {
  return v.length >= 2 && v.startsWith('"') && v.endsWith('"') ? v.slice(1, -1) : v
}

function choiceLabel(key: string, v: string): string {
  if (key !== "roles.default.thinking") return v
  return v === "default" ? "Harness default" : formatReasoning(v)
}

function FieldForm({ f, project, pending, run }: { f: PrefField; project: string; pending: boolean; run: RunAction }) {
  const raw = unquote(f.value)
  const choices = (f.enum ?? []).map((v) => ({ value: v, label: choiceLabel(f.key, v) }))
  const [value, setValue] = useState(f.kind === "choice" && raw === "" ? (choices[0]?.value ?? "") : raw)
  const [why, setWhy] = useState("")
  const id = `pref-${f.key}`
  return (
    <form
      className="mt-4 grid gap-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] sm:items-end"
      onSubmit={(e) => {
        e.preventDefault()
        void run(
          `/api/p/${encodeURIComponent(project)}/preferences`,
          { key: f.key, value, why: why.trim() },
          f.safety ? "Saved. It waits for an Operator to approve it." : "Saved.",
        ).then((ok) => ok && setWhy(""))
      }}
    >
      <div className="grid gap-1.5">
        <Label htmlFor={id} id={`${id}-label`}>
          New value
        </Label>
        {f.kind === "choice" ? (
          <Select value={value} onValueChange={(v) => setValue(String(v))} items={choices}>
            <SelectTrigger id={id} aria-labelledby={`${id}-label`} className={f.key === "roles.default.thinking" ? "h-9 w-full text-sm" : "h-9 w-full font-mono text-sm"}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {choices.map((c) => (
                <SelectItem key={c.value} value={c.value}>
                  {c.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : f.kind === "number" ? (
          <Input id={id} type="number" min={f.min} max={f.max} value={value} onChange={(e) => setValue(e.target.value)} required className="h-9 font-mono text-sm" />
        ) : (
          <Input id={id} value={value} onChange={(e) => setValue(e.target.value)} placeholder={f.kind} required className="h-9 font-mono text-sm" />
        )}
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor={`${id}-why`}>Why</Label>
        <Input id={`${id}-why`} value={why} onChange={(e) => setWhy(e.target.value)} required autoComplete="off" className="h-9 text-sm" />
      </div>
      <Button type="submit" size="lg" className="h-9" disabled={pending}>
        <FloppyDisk aria-hidden /> Save
      </Button>
    </form>
  )
}

function Waiting({
  w,
  d,
  project,
  pending,
  run,
  self,
  operator,
}: {
  w: PrefsPage["waiting"][number]
  d: PrefsPage
  project: string
  pending: boolean
  run: RunAction
  self: string
  operator: boolean
}) {
  const [confirmed, setConfirmed] = useState(false)
  const needsSelfConfirm = d.soleOperator && w.by === self
  const decide = (decision: "approve" | "reject") => async (why: string) => {
    return run(
      `/api/p/${encodeURIComponent(project)}/preferences/decide`,
      { proposal: w.name, decision, why, ...(confirmed ? { confirm: "1" } : {}) },
      decision === "approve" ? "Approved." : "Rejected.",
    )
  }
  return (
    <Card className="gap-3 border-amber-500/40 p-5">
      <p className="text-sm">
        <InfoTip label="Waiting change" className="mr-1 align-middle">
          A change someone asked for. An Operator approves or rejects it, and says why.
        </InfoTip>
        <code className="bg-muted rounded px-1.5 py-0.5 font-mono text-[0.8125rem]">{w.key}</code> ={" "}
        <code className="bg-muted rounded px-1.5 py-0.5 font-mono text-[0.8125rem]">{w.value}</code>
        <span className="text-muted-foreground">
          , asked by {w.by}: {w.why}
        </span>
      </p>
      {operator && (
        <div className="flex flex-wrap items-center gap-3">
          {needsSelfConfirm && (
            <label className="flex items-center gap-2 text-sm">
              <input type="checkbox" checked={confirmed} onChange={(e) => setConfirmed(e.target.checked)} className="size-4 accent-current" />
              I am the only Operator and confirm my own change
            </label>
          )}
          <div className="ml-auto flex gap-2">
            <Confirm
              trigger={
                <Button variant="outline" size="lg" disabled={pending}>
                  Reject
                </Button>
              }
              title="Reject this change?"
              description={`${w.key} stays as it is. ${w.by} is not asked again.`}
              confirmLabel="Reject"
              destructive
              field={{ label: "Why" }}
              onConfirm={decide("reject")}
            />
            <Confirm
              trigger={
                <Button size="lg" disabled={pending || (needsSelfConfirm && !confirmed)}>
                  Approve
                </Button>
              }
              title="Approve this change?"
              description={`${w.key} is set to ${w.value} on staging.`}
              confirmLabel="Approve"
              field={{ label: "Why" }}
              onConfirm={decide("approve")}
            />
          </div>
        </div>
      )}
    </Card>
  )
}

export function ProjectPreferencesPanel({
  project,
  detailed,
  embedded = false,
}: {
  project: string
  detailed: boolean
  embedded?: boolean
}) {
  const page = usePage<PrefsPage>(`/api/p/${encodeURIComponent(project)}/preferences${detailed ? "?view=detailed" : ""}`)
  const { pending, run } = useActions(page.refetch)
  const session = useApp((s) => s.session)
  const operator = session?.signedIn === true && session.operator
  const self = session?.signedIn ? session.email : ""

  return (
    <Loaded
      page={page}
      skeleton={<PageSkeleton rows={embedded ? 2 : 4} />}
      errorTitle={embedded ? `Could not load preferences for ${project}` : undefined}
      refreshLabel={embedded ? "The preferences could not be refreshed" : undefined}
    >
      {(d) => (
        <div>
          {d.busy && <BusyBanner>The factory is committing your change on staging. This page refreshes by itself.</BusyBanner>}
          <FailedBanner failed={d.failed} lead="The last change did not go through" />
          {!operator && <Notice>Only an Operator changes these settings; you see them as they are on staging.</Notice>}

          <div className={embedded ? "space-y-8" : "space-y-12"}>
            {d.waiting.length > 0 && (
              <Section title="Waiting for an Operator" info="Changes that wait for an Operator to approve or reject them.">
                <div className="grid gap-3">
                  {d.waiting.map((w) => (
                    <Waiting key={w.name} w={w} d={d} project={d.project} pending={pending} run={run} self={self} operator={operator} />
                  ))}
                </div>
              </Section>
            )}

            <Section
              title={d.detailed ? "Every setting" : "Settings"}
              info="The settings the factory follows for this project. Only an Operator can change them."
              description="Value on staging, and what each one does."
            >
              <ul className="grid grid-cols-1 gap-4 lg:grid-cols-2">
                {d.fields.map((f) => {
                  const editable = operator && f.file === d.editableFile
                  return (
                    <li key={f.key} className="min-w-0">
                      <Card className="h-full gap-0 p-5">
                        <div className="flex flex-wrap items-center gap-2">
                          <code className="font-mono text-sm font-medium">{f.key}</code>
                          <InfoTip label={f.key}>
                            One setting for this project. "Value on staging" is what the factory uses now. A setting that needs approval waits for an Operator after it is changed.
                          </InfoTip>
                          {f.safety && (
                            <Badge variant="outline" className="gap-1 border-amber-500/50 text-amber-800 dark:text-amber-300">
                              <ShieldWarning aria-hidden /> needs approval
                            </Badge>
                          )}
                        </div>
                        <p className="text-muted-foreground mt-1.5 text-sm text-pretty">{f.help}</p>
                        {d.detailed && (
                          <p className="text-muted-foreground mt-1 font-mono text-xs">
                            {f.file}
                            {!f.set && ", default"}
                          </p>
                        )}
                        <div className="mt-4 flex items-center gap-2 text-sm">
                          <span className="text-muted-foreground">Value on staging</span>
                          {f.value ? <code className="bg-muted rounded px-2 py-0.5 font-mono text-[0.8125rem]">{f.value}</code> : <span className="text-muted-foreground">not set: the default</span>}
                        </div>
                        {editable ? (
                          <FieldForm key={`${f.key}:${f.value}`} f={f} project={d.project} pending={pending} run={run} />
                        ) : (
                          operator && (
                            <p className="text-muted-foreground mt-4 flex items-center gap-1.5 border-t pt-3 text-xs">
                              <Lock className="size-3.5" aria-hidden /> a project fact: DevOps sets it
                            </p>
                          )
                        )}
                      </Card>
                    </li>
                  )
                })}
              </ul>
            </Section>

            {d.detailed && d.fixed.length > 0 && (
              <Section title="Fixed rules" info="Rules that no setting can change. They are built into the factory." description="No setting changes these.">
                <ul className="divide-y overflow-hidden rounded-xl border">
                  {d.fixed.map((r) => (
                    <li key={r} className="flex items-start gap-3 px-4 py-2.5 text-sm">
                      <Lock className="text-muted-foreground mt-0.5 size-4 shrink-0" aria-hidden />
                      {r}
                    </li>
                  ))}
                </ul>
              </Section>
            )}
          </div>
        </div>
      )}
    </Loaded>
  )
}
