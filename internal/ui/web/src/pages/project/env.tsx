import { Eye, EyeSlash, LockKey, PencilSimple, Plus, Trash } from "@phosphor-icons/react"
import { useState, type FormEvent } from "react"

import { api } from "@/api/client"
import type { EnvPage, ProjectEnvVar, ProjectEnvironment } from "@/api/types"
import { Confirm } from "@/components/confirm"
import { Button } from "@/components/optics/button"
import { Empty, EmptyContent, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { Textarea } from "@/components/optics/textarea"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { ScrollRegion } from "@/components/scroll-region"
import { CopyButton } from "@/components/ui-kit"
import { formatAgoAt, formatNumber } from "@/lib/format"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"
import { ProjectPageFrame, projectApi, useProjectName } from "@/pages/project/shared"
import { isTeamOnly, TeamOnlyPage } from "@/components/team-only"
import { IntegrationsSection } from "@/components/project-settings/integrations"
import { Tip } from "@/components/optics/tooltip"

const environmentInfo: Record<ProjectEnvironment, { label: string; hint: string }> = {
  development: { label: "Development", hint: "The factory's own runs: building, checking and verifying the project." },
  preview: { label: "Preview", hint: "The preview you open to try the project." },
  production: { label: "Production", hint: "The deploy step, when the project goes live." },
}

const howValuesAreKept =
  "Write-only. Values are encrypted here and handed only to the environments you pick: you can replace one, never read it back. Saved values are scrubbed from recorded output and logs."

type Preset = { name: string; environments: ProjectEnvironment[] }

function EnvDialog({
  project,
  page,
  existing,
  preset,
  open,
  onOpenChange,
  onSaved,
}: {
  project: string
  page: EnvPage
  existing: ProjectEnvVar | null
  preset?: Preset | undefined
  open: boolean
  onOpenChange: (open: boolean) => void
  onSaved: () => void
}) {
  const [name, setName] = useState(existing?.name ?? preset?.name ?? "")
  const [value, setValue] = useState("")
  const [envs, setEnvs] = useState<ProjectEnvironment[]>(existing?.environments ?? preset?.environments ?? page.environments)
  const [reveal, setReveal] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")

  const toggle = (env: ProjectEnvironment, on: boolean) => setEnvs((cur) => (on ? [...cur, env] : cur.filter((e) => e !== env)))

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (envs.length === 0) {
      setError("Pick at least one place to use it.")
      return
    }
    setBusy(true)
    setError("")
    try {
      await api.post(projectApi(project, "env"), { name: name.trim(), value, environments: envs })
      toast.success(existing ? `Updated ${name.trim()}.` : `Saved ${name.trim()}.`)
      onSaved()
      onOpenChange(false)
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not save the variable.")
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogPopup containerClassName="gap-5 pb-0">
        <form onSubmit={(e) => void submit(e)} className="grid gap-4" autoComplete="off">
          <DialogHeader>
            <DialogTitle>{existing ? `Replace ${existing.name}` : preset ? `Add ${preset.name}` : "Add a variable"}</DialogTitle>
            <DialogDescription>
              {existing
                ? "The saved value cannot be shown. Enter the new value to replace it and choose where it applies."
                : "The value is encrypted when you save it. You cannot read it back later, only replace it."}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-1.5">
            <Label htmlFor="env-name">Name</Label>
            <Input
              id="env-name"
              value={name}
              disabled={Boolean(existing || preset)}
              onChange={(e) => setName(e.target.value)}
              placeholder="STRIPE_SANDBOX_KEY"
              pattern="[A-Za-z_][A-Za-z0-9_]*"
              maxLength={128}
              required
              spellCheck={false}
              className="font-mono text-sm"
            />
          </div>
          <div className="grid gap-1.5">
            <div className="flex items-center justify-between">
              <Label htmlFor="env-value">Value</Label>
              <Button type="button" variant="ghost" size="sm" onClick={() => setReveal((r) => !r)} aria-pressed={reveal}>
                {reveal ? <EyeSlash aria-hidden /> : <Eye aria-hidden />} {reveal ? "Hide" : "Show"} what I type
              </Button>
            </div>
            <Textarea
              id="env-value"
              value={value}
              onChange={(e) => setValue(e.target.value)}
              rows={3}
              required
              maxLength={page.maxBytes}
              spellCheck={false}
              autoComplete="off"
              className={cn("font-mono text-sm", !reveal && "[-webkit-text-security:disc]")}
            />
          </div>
          <fieldset className="grid gap-2">
            <legend className="mb-1 text-sm font-medium">Use it in</legend>
            {page.environments.map((env) => (
              <label key={env} className="flex items-start gap-2 text-sm">
                <input type="checkbox" className="mt-0.5 rounded" checked={envs.includes(env)} onChange={(e) => toggle(env, e.target.checked)} />
                <span>
                  <span className="font-medium">{environmentInfo[env]?.label ?? env}</span>
                  <span className="text-muted-foreground block text-xs">{environmentInfo[env]?.hint}</span>
                </span>
              </label>
            ))}
          </fieldset>
          {error && (
            <p role="alert" className="text-danger text-xs">
              {error}
            </p>
          )}
          <DialogFooter>
            <DialogClose render={<Button type="button" variant="outline" />}>Cancel</DialogClose>
            <Button type="submit" disabled={busy || name.trim() === "" || value === ""}>
              {busy ? "Saving…" : existing ? "Replace value" : "Save variable"}
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  )
}

export function ProjectEnvPage() {
  const project = useProjectName()
  const page = usePage<EnvPage>(projectApi(project, "env"))
  const [dialog, setDialog] = useState<{ existing: ProjectEnvVar | null; preset?: Preset } | null>(null)

  const remove = async (name: string): Promise<boolean> => {
    try {
      await api.post(projectApi(project, "env/delete"), { name })
      toast.success(`Deleted ${name}.`)
      page.refetch()
      return true
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not delete the variable.")
      return false
    }
  }

  if (isTeamOnly(page)) return <TeamOnlyPage project={project} />

  return (
    <PageBody>
      <Loaded page={page} skeleton={<PageSkeleton rows={2} />}>
        {(d) => {
          const full = d.vars.length >= d.maxVars
          return (
            <>
              <ProjectPageFrame
                project={project}
                title={
                  <span className="inline-flex items-center gap-3">
                    Environment variables
                    <Tip label={howValuesAreKept}>
                      <span tabIndex={0} role="img" aria-label="Values are write-only" className="text-muted-foreground focus-visible:ring-ring/50 rounded outline-none focus-visible:ring-2">
                        <LockKey className="size-5" aria-hidden />
                      </span>
                    </Tip>
                  </span>
                }
                actions={
                  d.canEdit &&
                  d.vars.length > 0 && (
                    <Tip label={full ? `The limit is ${formatNumber(d.maxVars)} variables.` : undefined}>
                      <Button type="button" onClick={() => setDialog({ existing: null })} disabled={full} focusableWhenDisabled>
                        <Plus aria-hidden /> Add variable
                      </Button>
                    </Tip>
                  )
                }
              >
                <IntegrationsSection
                  integrations={d.integrations}
                  canEdit={d.canEdit}
                  onAddKey={(name) => setDialog({ existing: null, preset: { name, environments: d.keyEnvironments } })}
                />
                {d.vars.length === 0 ? (
                  <Empty>
                    <EmptyHeader>
                      <EmptyMedia variant="icon">
                        <LockKey />
                      </EmptyMedia>
                      <EmptyTitle>No variables yet</EmptyTitle>
                    </EmptyHeader>
                    {d.canEdit && (
                      <EmptyContent>
                        <Button type="button" onClick={() => setDialog({ existing: null })}>
                          <Plus aria-hidden /> Add variable
                        </Button>
                      </EmptyContent>
                    )}
                  </Empty>
                ) : (
                  <section aria-label="Variables" className="w-full">
                    <ScrollRegion label="Environment variables">
                      <table className="w-full text-sm">
                        <thead className="max-md:hidden">
                          <tr className="text-muted-foreground border-b text-left text-xs">
                            <th scope="col" className="py-2 pr-3 font-medium">
                              Name
                            </th>
                            <th scope="col" className="w-full px-3 py-2 font-medium">
                              Used in
                            </th>
                            <th scope="col" className="px-3 py-2 text-right font-medium">
                              Updated
                            </th>
                            {d.canEdit && (
                              <th scope="col" className="py-2 pl-3 text-right font-medium">
                                <span className="sr-only">Actions</span>
                              </th>
                            )}
                          </tr>
                        </thead>
                        <tbody className="divide-y">
                          {d.vars.map((v) => (
                            <tr key={v.name} className="group align-middle max-md:grid max-md:grid-cols-[minmax(0,1fr)_auto] max-md:items-center max-md:gap-x-3 max-md:gap-y-1 max-md:py-3">
                              <th scope="row" className="py-2.5 pr-3 text-left max-md:order-1 max-md:p-0">
                                <span className="inline-flex items-center gap-0.5">
                                  <span className="font-mono text-[0.8125rem] font-medium break-all md:break-normal md:whitespace-nowrap">{v.name}</span>
                                  <span className="pointer-coarse:opacity-100 opacity-0 transition-opacity focus-within:opacity-100 group-hover:opacity-100">
                                    <CopyButton text={v.name} label={`Copy the name ${v.name}`} />
                                  </span>
                                </span>
                                {v.requiredBy && <span className="text-muted-foreground block text-xs font-normal">Key for {v.requiredBy}</span>}
                              </th>
                              <td className="text-muted-foreground px-3 py-2.5 max-md:order-3 max-md:col-span-2 max-md:p-0 max-md:text-xs">{v.environments.map((e) => environmentInfo[e]?.label ?? e).join(", ")}</td>
                              <td className="text-muted-foreground px-3 py-2.5 text-right text-xs tabular-nums max-md:order-4 max-md:col-span-2 max-md:p-0 max-md:text-left">
                                <Tip label={v.updatedBy ? `By ${v.updatedBy}` : undefined}>
                                  <span tabIndex={v.updatedBy ? 0 : undefined}>{formatAgoAt(v.updatedAt)}</span>
                                </Tip>
                              </td>
                              {d.canEdit && (
                                <td className="py-2.5 pl-3 max-md:order-2 max-md:p-0">
                                  <div className="flex items-center justify-end gap-1">
                                    <Button type="button" variant="ghost" size="sm" onClick={() => setDialog({ existing: v })} aria-label={`Replace ${v.name}`}>
                                      <PencilSimple aria-hidden /> Replace
                                    </Button>
                                    <Confirm
                                      trigger={
                                        <Button type="button" variant="ghost" size="sm" className="text-danger hover:text-danger" aria-label={`Delete ${v.name}`}>
                                          <Trash aria-hidden /> Delete
                                        </Button>
                                      }
                                      title={`Delete ${v.name}?`}
                                      description="The next run, preview or deployment of this project no longer receives it. This cannot be undone."
                                      confirmLabel="Delete variable"
                                      destructive
                                      onConfirm={() => remove(v.name)}
                                    />
                                  </div>
                                </td>
                              )}
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </ScrollRegion>
                  </section>
                )}

                {dialog && (
                  <EnvDialog
                    key={dialog.preset?.name ?? dialog.existing?.name ?? "new"}
                    project={project}
                    page={d}
                    existing={dialog.existing}
                    preset={dialog.preset}
                    open
                    onOpenChange={(open) => {
                      if (!open) setDialog(null)
                    }}
                    onSaved={() => page.refetch()}
                  />
                )}
              </ProjectPageFrame>
            </>
          )
        }}
      </Loaded>
    </PageBody>
  )
}
