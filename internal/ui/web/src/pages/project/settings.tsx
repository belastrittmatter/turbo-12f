import { Archive, GearSix, Info, SlidersHorizontal, Trash, UsersThree } from "@phosphor-icons/react"
import { useState, type FormEvent, type ReactNode } from "react"
import { Link, useNavigate, useSearchParams } from "react-router"

import { api } from "@/api/client"
import type { PrefsPage, ProductPage } from "@/api/types"
import { Confirm } from "@/components/confirm"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { ProductPreferencesPanel } from "@/components/product-preferences"
import { ProductAccessPanel } from "@/components/product-share-dialog"
import { ViewSwitch, useDetailed } from "@/components/view-switch"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { formatTime } from "@/lib/format"
import { safeGitHubRepoURL } from "@/lib/github-repo"
import { fetchHome } from "@/lib/home"
import { refreshProducts } from "@/lib/products"
import { useApp } from "@/lib/store"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"
import { ProjectPageFrame, projectApi, projectPath, useProjectName } from "@/pages/project/shared"

type SettingsTab = "general" | "preferences" | "access" | "danger"

function DeleteProjectDialog({ product, open, onOpenChange }: { product: string; open: boolean; onOpenChange: (open: boolean) => void }) {
  const navigate = useNavigate()
  const [confirmName, setConfirmName] = useState("")
  const [deleteConversations, setDeleteConversations] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")

  const handleOpen = (next: boolean) => {
    onOpenChange(next)
    if (!next) {
      setConfirmName("")
      setDeleteConversations(false)
      setError("")
    }
  }

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (confirmName.trim() !== product) {
      setError(`Type "${product}" to confirm deletion.`)
      return
    }
    setBusy(true)
    setError("")
    try {
      const res = await api.post<{ ok: boolean; notice: string }>(`${projectApi(product)}/delete`, {
        confirmName: confirmName.trim(),
        deleteConversations: deleteConversations ? "1" : "0",
      })
      toast.success(res.notice)
      await Promise.all([fetchHome().catch(() => undefined), refreshProducts()])
      handleOpen(false)
      navigate("/", { replace: true })
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not delete project.")
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpen}>
      <DialogPopup containerClassName="gap-5 pb-0">
        <form onSubmit={(e) => void submit(e)} className="grid gap-4">
          <DialogHeader>
            <DialogTitle className="text-danger">Delete {product}</DialogTitle>
            <DialogDescription>
              This disconnects the project from the factory, removes its team access, Observer watches and environment variables, and deletes the local clone inside the factory home. Remote GitHub repositories are never deleted.
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-1.5">
            <Label htmlFor="delete-confirm-name">
              Type <span className="font-mono font-semibold">{product}</span> to confirm
            </Label>
            <Input
              id="delete-confirm-name"
              value={confirmName}
              onChange={(e) => {
                setConfirmName(e.target.value)
                setError("")
              }}
              placeholder={product}
              autoComplete="off"
              className="font-mono text-sm"
            />
          </div>
          <label className="flex items-start gap-2 text-xs">
            <input type="checkbox" checked={deleteConversations} onChange={(e) => setDeleteConversations(e.target.checked)} className="mt-0.5 rounded" />
            <span>Also permanently delete all conversations and run history for this project</span>
          </label>
          {error && (
            <p role="alert" className="text-danger text-xs">
              {error}
            </p>
          )}
          <DialogFooter>
            <DialogClose render={<Button type="button" variant="outline" />}>Cancel</DialogClose>
            <Button type="submit" variant="destructive" disabled={busy || confirmName.trim() !== product}>
              {busy ? "Deleting…" : "Delete project"}
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  )
}

function ProjectDangerZone({ product }: { product: string }) {
  const page = usePage<PrefsPage>(`${projectApi(product, "preferences")}`)
  const [archiving, setArchiving] = useState(false)
  const [deleteOpen, setDeleteOpen] = useState(false)

  const archived = Boolean(page.data?.archived)

  const toggleArchive = async (next: boolean) => {
    setArchiving(true)
    try {
      const res = await api.post<{ ok: boolean; archived: boolean; notice: string }>(`${projectApi(product)}/archive`, {
        archived: next ? "1" : "0",
      })
      toast.success(res.notice)
      await Promise.all([fetchHome().catch(() => undefined), refreshProducts()])
      page.refetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not update archive status.")
    } finally {
      setArchiving(false)
    }
  }

  return (
    <div className="grid max-w-3xl gap-4">
      <Card className="p-5">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-1">
            <div className="flex items-center gap-2">
              <Archive className="size-4" aria-hidden />
              <h2 className="text-sm font-semibold">{archived ? "Restore project" : "Archive project"}</h2>
              {archived && <Badge variant="secondary">Archived</Badge>}
            </div>
            <p className="text-muted-foreground max-w-xl text-xs">
              {archived
                ? "Restore this project to the active sidebar and project picker so teams can open new conversations again."
                : "Hide this project from the active sidebar and chatbox project picker. Existing conversations and local repository files stay intact and can be restored anytime."}
            </p>
            {page.data?.archivedAt && <p className="text-muted-foreground text-xs">Archived at {page.data.archivedAt}</p>}
          </div>
          {archived ? (
            <Button type="button" variant="outline" size="sm" disabled={archiving} onClick={() => void toggleArchive(false)}>
              <Archive aria-hidden /> {archiving ? "Restoring…" : "Restore project"}
            </Button>
          ) : (
            <Confirm
              trigger={
                <Button type="button" variant="outline" size="sm" disabled={archiving}>
                  <Archive aria-hidden /> Archive project
                </Button>
              }
              title={`Archive ${product}?`}
              description="It disappears from your active sidebar and project picker until restored. No conversations or repository files are deleted."
              confirmLabel="Archive project"
              onConfirm={async () => {
                await toggleArchive(true)
                return true
              }}
            />
          )}
        </div>
      </Card>

      <Card className="border-destructive/40 p-5">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-1">
            <div className="text-danger flex items-center gap-2">
              <Trash className="size-4" aria-hidden />
              <h2 className="text-sm font-semibold">Delete project</h2>
            </div>
            <p className="text-muted-foreground max-w-xl text-xs">
              Disconnects <span className="font-mono">{product}</span> from the factory, removes its team access, Observer targets and environment variables, and removes its local clone inside the factory home. Remote GitHub repositories remain untouched.
            </p>
          </div>
          <Button type="button" variant="destructive" size="sm" onClick={() => setDeleteOpen(true)}>
            <Trash aria-hidden /> Delete project
          </Button>
        </div>
      </Card>

      <DeleteProjectDialog product={product} open={deleteOpen} onOpenChange={setDeleteOpen} />
    </div>
  )
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid gap-1 py-2.5 sm:grid-cols-[11rem_minmax(0,1fr)] sm:items-center">
      <dt className="text-muted-foreground text-xs font-medium">{label}</dt>
      <dd className="min-w-0 text-sm">{children}</dd>
    </div>
  )
}

function GeneralPanel({ product }: { product: string }) {
  const page = usePage<ProductPage>(projectApi(product))
  return (
    <Loaded page={page} skeleton={<PageSkeleton rows={1} />}>
      {(d) => {
        const repo = d.repository
        const repoUrl = repo.slug ? safeGitHubRepoURL({ slug: repo.slug, url: repo.url }) : undefined
        return (
          <div className="grid max-w-3xl gap-4">
            <Card className="p-5">
              <h2 className="mb-1 text-sm font-semibold">Project</h2>
              <dl className="divide-y">
                <Row label="Name">
                  <span className="font-mono">{d.product}</span>
                </Row>
                <Row label="Type">{repo.stack || repo.productType ? <Badge variant="secondary">{repo.stack || repo.productType}</Badge> : <span className="text-muted-foreground">Not detected</span>}</Row>
                <Row label="Repository">
                  {repo.slug ? (
                    repoUrl ? (
                      <a href={repoUrl} target="_blank" rel="noopener noreferrer" className="font-mono text-xs underline underline-offset-2">
                        {repo.slug}
                      </a>
                    ) : (
                      <span className="font-mono text-xs">{repo.slug}</span>
                    )
                  ) : (
                    <span className="text-muted-foreground">Not published to GitHub yet</span>
                  )}
                </Row>
                <Row label="Default branch">{repo.defaultBranch ? <span className="font-mono text-xs">{repo.defaultBranch}</span> : <span className="text-muted-foreground">None</span>}</Row>
                <Row label="Staging branch">{repo.stagingBranch ? <span className="font-mono text-xs">{repo.stagingBranch}</span> : <span className="text-muted-foreground">None</span>}</Row>
                <Row label="Health">
                  <Badge variant={repo.healthy ? "secondary" : "destructive"}>{repo.healthy ? "Repository healthy" : "Repository issue"}</Badge>
                  {!repo.healthy && repo.diagnostic && <p className="text-muted-foreground mt-1 text-xs">{repo.diagnostic}</p>}
                </Row>
                <Row label="Team">
                  {d.team ? (
                    <Link to={`/t/${encodeURIComponent(d.team.slug)}`} className="underline underline-offset-2">
                      {d.team.name}
                    </Link>
                  ) : (
                    <span className="text-muted-foreground">No team</span>
                  )}
                </Row>
                <Row label="Your access">
                  <Badge variant="outline" className="capitalize">{d.level}</Badge>
                </Row>
                <Row label="Status">
                  {d.archived ? <Badge variant="secondary">Archived{d.archivedAt ? ` ${d.archivedAt}` : ""}</Badge> : <Badge variant="secondary">Active</Badge>}
                </Row>
                {d.started > 0 && <Row label="First conversation">{formatTime(d.started)}</Row>}
              </dl>
            </Card>
            <Card className="flex flex-wrap items-start gap-3 p-4 text-xs">
              <Info className="mt-0.5 size-4 shrink-0" aria-hidden />
              <p className="text-muted-foreground min-w-0 flex-1">
                The name, type and branches come from the project's own configuration in its repository. Changing the branches or type goes through the factory's safety review: use the detailed view of Preferences.
              </p>
              <Button render={<Link to={`${projectPath(product, "settings")}?tab=preferences&view=detailed`} />} variant="outline" size="xs">
                Open detailed preferences
              </Button>
            </Card>
          </div>
        )
      }}
    </Loaded>
  )
}

const tabs: { id: SettingsTab; label: string; icon: typeof GearSix }[] = [
  { id: "general", label: "General", icon: GearSix },
  { id: "preferences", label: "Preferences", icon: SlidersHorizontal },
  { id: "access", label: "Access & sharing", icon: UsersThree },
]

export function ProjectSettingsPage() {
  const product = useProjectName()
  const [params, setParams] = useSearchParams()
  const detailed = useDetailed()
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)

  const rawTab = params.get("tab")
  const tab: SettingsTab = rawTab === "preferences" || rawTab === "access" ? rawTab : rawTab === "danger" && operator ? "danger" : "general"

  const selectTab = (next: SettingsTab) => {
    const nextParams = new URLSearchParams(params)
    if (next === "general") nextParams.delete("tab")
    else nextParams.set("tab", next)
    setParams(nextParams, { replace: true })
  }

  const tabClass = (active: boolean, danger = false) =>
    cn(
      "focus-visible:ring-ring/50 inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-sm font-medium transition-colors outline-none focus-visible:ring-2",
      danger
        ? active
          ? "bg-destructive text-destructive-foreground border-destructive"
          : "text-danger hover:bg-destructive/10"
        : active
          ? "bg-foreground text-background border-foreground"
          : "text-muted-foreground hover:bg-accent hover:text-foreground",
    )

  return (
    <PageBody>
      <ProjectPageFrame
        product={product}
        title="Settings"
        description="General details, preferences, who has access, and archiving or deleting this project."
        actions={tab === "preferences" ? <ViewSwitch /> : undefined}
      >
        <div role="tablist" aria-label="Project settings sections" className="mb-6 flex flex-wrap gap-2 border-b pb-3">
          {tabs.map(({ id, label, icon: Icon }) => (
            <button key={id} type="button" role="tab" aria-selected={tab === id} onClick={() => selectTab(id)} className={tabClass(tab === id)}>
              <Icon className="size-4" aria-hidden /> {label}
            </button>
          ))}
          {operator && (
            <button type="button" role="tab" aria-selected={tab === "danger"} onClick={() => selectTab("danger")} className={tabClass(tab === "danger", true)}>
              <Archive className="size-4" aria-hidden /> Archive & delete
            </button>
          )}
        </div>

        {tab === "general" && <GeneralPanel key={product} product={product} />}
        {tab === "preferences" && <ProductPreferencesPanel key={product} product={product} detailed={detailed} />}
        {tab === "access" && (
          <div className="max-w-3xl">
            <ProductAccessPanel key={product} product={product} />
          </div>
        )}
        {tab === "danger" && operator && <ProjectDangerZone key={product} product={product} />}
      </ProjectPageFrame>
    </PageBody>
  )
}
