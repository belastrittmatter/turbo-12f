import { Lock, PencilSimple, ShieldWarning } from "@phosphor-icons/react"
import { useState, type ReactNode } from "react"

import type { PrefField, PrefsPage } from "@/api/types"
import { BusyBanner, FailedBanner, Notice } from "@/components/banners"
import { Confirm } from "@/components/confirm"
import { Button } from "@/components/optics/button"
import { Tip } from "@/components/optics/tooltip"
import { Loaded, PageSkeleton } from "@/components/page"
import { FieldForm, fieldTip } from "@/components/project-settings/field-form"
import { prefGroup, prefGroups, prefLabel, prefValueText, roleKey, sentence } from "@/components/project-settings/pref-labels"
import { RoleModels } from "@/components/project-settings/role-models"
import { useApp } from "@/lib/store"
import { useActions, type RunAction } from "@/lib/use-actions"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"

const monoKinds: Record<string, true> = { text: true, number: true, list: true, command: true, paths: true, slug: true }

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
        <span className="font-medium">{label}</span> to <code className="bg-muted rounded px-1.5 py-0.5 font-mono text-[0.8125rem] [overflow-wrap:anywhere]">{w.value}</code>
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

/** The value as it reads in a row: mono for numbers and lists, a muted single word when nothing is set. */
function ValueText({ f }: { f: PrefField }) {
  const text = prefValueText(f)
  return <span className={cn("min-w-0 text-sm [overflow-wrap:anywhere]", text && monoKinds[f.kind] && "font-mono text-[0.8125rem]", !text && "text-muted-foreground")}>{text || "Default"}</span>
}

/** A read-only value from the project's own configuration: label and value; the help waits in a tooltip. */
function FactRow({ f, detailed }: { f: PrefField; detailed: boolean }) {
  return (
    <li className="flex flex-col gap-0.5 py-2 @xl/main:flex-row @xl/main:items-baseline @xl/main:justify-between @xl/main:gap-6">
      <Tip label={fieldTip(f, detailed)}>
        <span className="text-sm font-medium @xl/main:shrink-0">{prefLabel(f.key)}</span>
      </Tip>
      <span className="min-w-0 @xl/main:max-w-[65%] @xl/main:text-right">
        <ValueText f={f} />
      </span>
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
  return (
    <li className="py-3">
      <div className="flex flex-col gap-2 @xl/main:flex-row @xl/main:items-center @xl/main:justify-between @xl/main:gap-6">
        <div className="min-w-0">
          <p className="flex items-center gap-1.5 text-sm font-medium">
            <Tip label={fieldTip(f, d.detailed)}>
              <span>{prefLabel(f.key)}</span>
            </Tip>
            {f.safety && (
              <Tip label="An Operator approves a change first">
                <span role="img" aria-label="An Operator approves a change first" className="text-warning grid size-5 place-items-center">
                  <ShieldWarning className="size-4" aria-hidden />
                </span>
              </Tip>
            )}
          </p>
          <p className="text-muted-foreground line-clamp-2 text-sm text-pretty">{sentence(f.help)}</p>
        </div>
        <div className="flex min-w-0 flex-wrap items-center gap-x-2 @xl/main:max-w-[50%] @xl/main:shrink-0 @xl/main:flex-nowrap @xl/main:justify-end @xl/main:text-right">
          <ValueText f={f} />
          {editable && !editing && (
            <Button type="button" variant="ghost" size="sm" disabled={pending} onClick={() => setEditing(f.key)} aria-label={`Change ${prefLabel(f.key)}`}>
              <PencilSimple aria-hidden /> Change
            </Button>
          )}
        </div>
      </div>
      {editable && editing && <FieldForm key={`${f.key}:${f.value}`} f={f} project={d.project} pending={pending} run={run} onDone={() => setEditing(null)} />}
    </li>
  )
}

function LockMark({ label, tip }: { label: string; tip: string }) {
  return (
    <Tip label={tip}>
      <span role="img" aria-label={label} className="text-muted-foreground grid size-5 place-items-center">
        <Lock className="size-4" aria-hidden />
      </span>
    </Tip>
  )
}

function Group({ id, title, aside, children }: { id: string; title: string; aside?: ReactNode; children: ReactNode }) {
  return (
    <section aria-labelledby={`pref-${id}`}>
      <h3 id={`pref-${id}`} className="flex items-center gap-2 text-base font-semibold">
        {title}
        {aside}
      </h3>
      {children}
    </section>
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
        <div className="space-y-8">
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
            const fields = d.fields.filter((f) => prefGroup(f, d.editableFile) === g.id && (d.detailed || f.key !== "schema"))
            if (fields.length === 0) return null
            const roles = fields.filter((f) => roleKey(f.key))
            const rows = fields.filter((f) => !roleKey(f.key))
            const facts = g.id === "facts"
            return (
              <Group key={g.id} id={g.id} title={g.title} aside={facts && <LockMark label="Set by DevOps in the repository" tip="DevOps sets these in the project's repository." />}>
                {roles.length > 0 && (
                  <div className="mt-2">
                    <RoleModels fields={roles} d={d} operator={operator} editing={editing} setEditing={setEditing} pending={pending} run={run} />
                  </div>
                )}
                {rows.length > 0 && (
                  <ul className={cn("divide-y border-y", roles.length > 0 ? "mt-4" : "mt-2")}>
                    {rows.map((f) =>
                      facts ? (
                        <FactRow key={`${f.file}:${f.key}`} f={f} detailed={d.detailed} />
                      ) : (
                        <FieldRow key={`${f.file}:${f.key}`} f={f} d={d} operator={operator} editing={editing === f.key} setEditing={setEditing} pending={pending} run={run} />
                      ),
                    )}
                  </ul>
                )}
              </Group>
            )
          })}

          {d.detailed && d.fixed.length > 0 && (
            <Group id="fixed" title="Fixed rules" aside={<LockMark label="Built into the factory" tip="Built into the factory, so no setting turns them off." />}>
              <ul className="mt-2 divide-y border-y">
                {d.fixed.map((r) => (
                  <li key={r} className="py-2 text-sm">
                    {r}
                  </li>
                ))}
              </ul>
            </Group>
          )}
        </div>
      )}
    </Loaded>
  )
}
