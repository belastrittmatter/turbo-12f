import { FloppyDisk, Lock, PencilSimple, ShieldWarning } from "@phosphor-icons/react"
import { useState } from "react"

import type { PrefField, PrefsPage } from "@/api/types"
import { BusyBanner, FailedBanner, Notice } from "@/components/banners"
import { Confirm } from "@/components/confirm"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { Loaded, PageSkeleton } from "@/components/page"
import { prefGroup, prefGroups, prefLabel, prefValueText, unquote } from "@/components/project-settings/pref-labels"
import { InfoTip } from "@/components/ui-kit"
import { formatReasoning } from "@/lib/reasoning"
import { useApp } from "@/lib/store"
import { useActions, type RunAction } from "@/lib/use-actions"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"

function choiceLabel(key: string, v: string): string {
  if (!key.endsWith(".thinking")) return v
  return v === "default" ? "Harness default" : formatReasoning(v)
}

const monoKinds = new Set(["text", "number", "list", "command", "paths", "slug"])

function FieldForm({ f, project, pending, run, onDone }: { f: PrefField; project: string; pending: boolean; run: RunAction; onDone: () => void }) {
  const raw = unquote(f.value)
  const choices = (f.enum ?? []).map((v) => ({ value: v, label: choiceLabel(f.key, v) }))
  const [value, setValue] = useState(f.kind === "choice" && raw === "" ? (choices[0]?.value ?? "") : raw)
  const [why, setWhy] = useState("")
  const id = `pref-${f.key}`
  return (
    <form
      className="grid gap-3 pt-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] sm:items-end"
      onSubmit={(e) => {
        e.preventDefault()
        void run(`/api/p/${encodeURIComponent(project)}/preferences`, { key: f.key, value, why: why.trim() }, f.safety ? "Saved. It waits for an Operator to approve it." : "Saved.").then(
          (ok) => ok && onDone(),
        )
      }}
    >
      <div className="grid gap-1.5">
        <Label htmlFor={id} id={`${id}-label`}>
          New value
        </Label>
        {f.kind === "choice" ? (
          <Select value={value} onValueChange={(v) => setValue(String(v))} items={choices}>
            <SelectTrigger id={id} aria-labelledby={`${id}-label`} className="h-9 w-full text-sm">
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
      <div className="flex gap-2">
        <Button type="submit" className="h-9" disabled={pending}>
          <FloppyDisk aria-hidden /> Save
        </Button>
        <Button type="button" variant="ghost" className="h-9" onClick={onDone}>
          Cancel
        </Button>
      </div>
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
  const label = prefLabel(w.key)
  return (
    <li className="relative py-4 pl-5">
      {operator && <span className="kerb absolute inset-y-3 left-0 w-1 rounded-full" aria-hidden />}
      <p className="text-sm text-pretty">
        <span className="font-medium">{label}</span> to <code className="bg-muted rounded px-1.5 py-0.5 font-mono text-[0.8125rem]">{w.value}</code>
        <span className="text-muted-foreground">
          . {w.by} asked: {w.why}
        </span>
      </p>
      {operator && (
        <div className="mt-3 flex flex-wrap items-center gap-3">
          {needsSelfConfirm && (
            <label className="flex items-center gap-2 text-sm">
              <input type="checkbox" checked={confirmed} onChange={(e) => setConfirmed(e.target.checked)} className="size-4 accent-current" />I am the only Operator and confirm my own change
            </label>
          )}
          <div className="flex gap-2 sm:ml-auto">
            <Confirm
              trigger={
                <Button variant="outline" disabled={pending}>
                  Reject
                </Button>
              }
              title="Reject this change?"
              description={`${label} stays as it is. ${w.by} is not asked again.`}
              confirmLabel="Reject"
              destructive
              field={{ label: "Why" }}
              onConfirm={decide("reject")}
            />
            <Confirm
              trigger={<Button disabled={pending || (needsSelfConfirm && !confirmed)}>Approve</Button>}
              title="Approve this change?"
              description={`${label} is set to ${w.value} on staging.`}
              confirmLabel="Approve"
              field={{ label: "Why" }}
              onConfirm={decide("approve")}
            />
          </div>
        </div>
      )}
    </li>
  )
}

function FieldRow({
  f,
  d,
  operator,
  editing,
  setEditing,
  pending,
  run,
}: {
  f: PrefField
  d: PrefsPage
  operator: boolean
  editing: boolean
  setEditing: (key: string | null) => void
  pending: boolean
  run: RunAction
}) {
  const editable = operator && f.file === d.editableFile
  const text = prefValueText(f)
  return (
    <li className="py-4">
      <div className="grid gap-x-8 gap-y-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,16rem)] sm:items-start">
        <div className="min-w-0">
          <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm font-medium">
            {prefLabel(f.key)}
            {f.safety && (
              <Badge variant="outline" className="border-warning/50 text-warning gap-1">
                <ShieldWarning aria-hidden /> Needs approval
              </Badge>
            )}
            <InfoTip label={prefLabel(f.key)}>{f.safety ? "A change waits for an Operator to approve it before it takes effect." : "A change takes effect on staging as soon as it is saved."}</InfoTip>
          </p>
          <p className="text-muted-foreground mt-0.5 text-sm text-pretty">{f.help.charAt(0).toUpperCase() + f.help.slice(1)}</p>
          {d.detailed && (
            <p className="text-muted-foreground mt-1 font-mono text-xs">
              {f.key}, {f.file}
              {!f.set && ", default"}
            </p>
          )}
        </div>
        <div className="flex min-w-0 items-start justify-between gap-3 sm:justify-end">
          <p className={cn("min-w-0 text-sm break-words sm:text-right", text && monoKinds.has(f.kind) && "font-mono text-[0.8125rem]", !text && "text-muted-foreground")}>
            {text || "Not set, so the default applies"}
          </p>
          {editable && !editing && (
            <Button type="button" variant="outline" size="sm" disabled={pending} onClick={() => setEditing(f.key)} aria-label={`Change ${prefLabel(f.key)}`}>
              <PencilSimple aria-hidden /> Change
            </Button>
          )}
        </div>
      </div>
      {editable && editing && <FieldForm key={`${f.key}:${f.value}`} f={f} project={d.project} pending={pending} run={run} onDone={() => setEditing(null)} />}
      {operator && !editable && (
        <p className="text-muted-foreground mt-1.5 flex items-center gap-1.5 text-xs">
          <Lock className="size-3.5" aria-hidden /> Set in the project's own configuration by DevOps
        </p>
      )}
    </li>
  )
}

export function ProjectPreferencesPanel({ project, detailed, embedded = false }: { project: string; detailed: boolean; embedded?: boolean }) {
  const page = usePage<PrefsPage>(`/api/p/${encodeURIComponent(project)}/preferences${detailed ? "?view=detailed" : ""}`)
  const { pending, run } = useActions(page.refetch)
  const session = useApp((s) => s.session)
  const operator = session?.signedIn === true && session.operator
  const self = session?.signedIn ? session.email : ""
  const [editing, setEditing] = useState<string | null>(null)

  return (
    <Loaded
      page={page}
      skeleton={<PageSkeleton rows={embedded ? 2 : 4} />}
      errorTitle={embedded ? `Could not load preferences for ${project}` : undefined}
      refreshLabel={embedded ? "The preferences could not be refreshed" : undefined}
    >
      {(d) => (
        <div className="space-y-10">
          {d.busy && <BusyBanner>The factory is committing your change on staging. This page refreshes by itself.</BusyBanner>}
          <FailedBanner failed={d.failed} lead="The last change did not go through" />
          {!operator && <Notice>Only an Operator changes these settings; you see them as they are on staging.</Notice>}

          {d.waiting.length > 0 && (
            <section aria-labelledby="pref-waiting">
              <h3 id="pref-waiting" className="text-base font-semibold">
                Waiting for an Operator
              </h3>
              <ul className="mt-1 divide-y">
                {d.waiting.map((w) => (
                  <Waiting key={w.name} w={w} d={d} project={d.project} pending={pending} run={run} self={self} operator={operator} />
                ))}
              </ul>
            </section>
          )}

          {prefGroups.map((g) => {
            const fields = d.fields.filter((f) => prefGroup(f, d.editableFile) === g.id)
            if (fields.length === 0) return null
            return (
              <section key={g.id} aria-labelledby={`pref-${g.id}`}>
                <h3 id={`pref-${g.id}`} className="text-base font-semibold">
                  {g.title}
                </h3>
                <p className="text-muted-foreground text-sm">{g.blurb}</p>
                <ul className="mt-2 divide-y border-y">
                  {fields.map((f) => (
                    <FieldRow key={`${f.file}:${f.key}`} f={f} d={d} operator={operator} editing={editing === f.key} setEditing={setEditing} pending={pending} run={run} />
                  ))}
                </ul>
              </section>
            )
          })}

          {d.detailed && d.fixed.length > 0 && (
            <section aria-labelledby="pref-fixed">
              <h3 id="pref-fixed" className="text-base font-semibold">
                Rules nobody can change
              </h3>
              <p className="text-muted-foreground text-sm">They are built into the factory, so no setting turns them off.</p>
              <ul className="mt-2 divide-y border-y">
                {d.fixed.map((r) => (
                  <li key={r} className="flex items-start gap-3 py-2.5 text-sm">
                    <Lock className="text-muted-foreground mt-0.5 size-4 shrink-0" aria-hidden />
                    {r}
                  </li>
                ))}
              </ul>
            </section>
          )}
        </div>
      )}
    </Loaded>
  )
}
