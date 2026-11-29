import { Eye, EyeSlash, LockKey, PencilSimple, Plus, Trash } from "@phosphor-icons/react"
import { useState, type FormEvent } from "react"

import { api } from "@/api/client"
import type { EnvPage, ProjectEnvVar, ProjectEnvironment } from "@/api/types"
import { Confirm } from "@/components/confirm"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { Textarea } from "@/components/optics/textarea"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { ScrollRegion } from "@/components/scroll-region"
import { Tile } from "@/components/ui-kit"
import { formatAgoAt, formatNumber } from "@/lib/format"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"
import { ProjectPageFrame, projectApi, useProjectName } from "@/pages/project/shared"

const environmentInfo: Record<ProjectEnvironment, { label: string; hint: string }> = {
  development: { label: "Development", hint: "The factory's own runs: building, checking and verifying the project." },
  preview: { label: "Preview", hint: "The project's preview server." },
  production: { label: "Production", hint: "The deploy step." },
}

const tip = "Variables handed to the processes the factory starts for this project. A saved value is never shown again, and it is scrubbed from the logs and evidence the factory records."

function EnvBadges({ envs }: { envs: ProjectEnvironment[] }) {
  return (
    <div className="flex flex-wrap gap-1">
      {envs.map((e) => (
        <Badge key={e} variant={e === "production" ? "destructive" : e === "preview" ? "secondary" : "outline"} className="text-[0.6875rem]">
          {environmentInfo[e]?.label ?? e}
        </Badge>
      ))}
    </div>
  )
}

function EnvDialog({
  project,
  page,
  existing,
  open,
  onOpenChange,
  onSaved,
}: {
  project: string
  page: EnvPage
  existing: ProjectEnvVar | null
  open: boolean
  onOpenChange: (open: boolean) => void
  onSaved: () => void
}) {
  const [name, setName] = useState(existing?.name ?? "")
  const [value, setValue] = useState("")
  const [envs, setEnvs] = useState<ProjectEnvironment[]>(existing?.environments ?? page.environments)
  const [reveal, setReveal] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")

  const toggle = (env: ProjectEnvironment, on: boolean) => setEnvs((cur) => (on ? [...cur, env] : cur.filter((e) => e !== env)))

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (envs.length === 0) {
      setError("Pick at least one environment.")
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
            <DialogTitle>{existing ? `Replace ${existing.name}` : "Add an environment variable"}</DialogTitle>
            <DialogDescription>
              {existing
                ? "The saved value cannot be shown. Enter the new value to replace it and choose where it applies."
                : "The value is encrypted when you save it and cannot be read back."}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-1.5">
            <Label htmlFor="env-name">Name</Label>
            <Input
              id="env-name"
              value={name}
              disabled={Boolean(existing)}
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
              <Button type="button" variant="ghost" size="xs" onClick={() => setReveal((r) => !r)} aria-pressed={reveal}>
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
            <legend className="mb-1 text-sm font-medium">Applies to</legend>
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
  const [dialog, setDialog] = useState<{ existing: ProjectEnvVar | null } | null>(null)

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

  return (
    <PageBody>
      <Loaded page={page} skeleton={<PageSkeleton rows={2} />}>
        {(d) => (
          <ProjectPageFrame
            project={project}
            title="Environment Variables"
            description="Encrypted settings and secrets for this project's builds, previews and deployments."
            actions={
              d.canEdit && (
                <Button type="button" size="sm" onClick={() => setDialog({ existing: null })} disabled={d.vars.length >= d.maxVars}>
                  <Plus aria-hidden /> Add variable
                </Button>
              )
            }
          >
            <div className="space-y-4">
              <Alert>
                <LockKey aria-hidden />
                <AlertTitle>Values are write-only</AlertTitle>
                <AlertDescription>
                  Each value is encrypted on this machine and handed only to the processes of the environments you pick. Nobody can read it back here: to change a value, replace it. The factory scrubs saved values from the command output it records as evidence and logs.
                </AlertDescription>
              </Alert>

              <Tile id="project-env" info={tip} title="Variables" icon={<LockKey aria-hidden />} action={<span className="text-muted-foreground text-xs tabular-nums">{formatNumber(d.vars.length)} of {formatNumber(d.maxVars)}</span>}>
                {d.vars.length === 0 ? (
                  <p className="text-muted-foreground text-sm">
                    No variables yet.{d.canEdit ? " Add one and it reaches the next run, preview or deployment of this project." : " Only an Operator or an Editor of this project can add them."}
                  </p>
                ) : (
                  <ScrollRegion label="Environment variables" className="rounded-lg border">
                    <table className="w-full text-sm">
                      <thead>
                        <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
                          <th scope="col" className="px-3 py-2 font-medium">Name</th>
                          <th scope="col" className="px-3 py-2 font-medium">Value</th>
                          <th scope="col" className="px-3 py-2 font-medium">Environments</th>
                          <th scope="col" className="px-3 py-2 font-medium">Last saved</th>
                          {d.canEdit && (
                            <th scope="col" className="px-3 py-2 text-right font-medium">
                              <span className="sr-only">Actions</span>
                            </th>
                          )}
                        </tr>
                      </thead>
                      <tbody className="divide-y">
                        {d.vars.map((v) => (
                          <tr key={v.name} className="align-middle">
                            <th scope="row" className="px-3 py-2 text-left font-mono text-xs font-medium">{v.name}</th>
                            <td className="text-muted-foreground px-3 py-2 font-mono text-xs tracking-widest" aria-label="Value hidden">••••••••••••</td>
                            <td className="px-3 py-2">
                              <EnvBadges envs={v.environments} />
                            </td>
                            <td className="text-muted-foreground px-3 py-2 text-xs">
                              {formatAgoAt(v.updatedAt)}
                              {v.updatedBy ? ` by ${v.updatedBy}` : ""}
                            </td>
                            {d.canEdit && (
                              <td className="px-3 py-2">
                                <div className="flex items-center justify-end gap-1">
                                  <Button type="button" variant="ghost" size="xs" onClick={() => setDialog({ existing: v })}>
                                    <PencilSimple aria-hidden /> Replace
                                  </Button>
                                  <Confirm
                                    trigger={
                                      <Button type="button" variant="ghost" size="xs" aria-label={`Delete ${v.name}`}>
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
                )}
              </Tile>
            </div>

            {dialog && (
              <EnvDialog
                key={dialog.existing?.name ?? "new"}
                project={project}
                page={d}
                existing={dialog.existing}
                open
                onOpenChange={(open) => {
                  if (!open) setDialog(null)
                }}
                onSaved={() => page.refetch()}
              />
            )}
          </ProjectPageFrame>
        )}
      </Loaded>
    </PageBody>
  )
}
