import { Archive, GearSix, Trash, UsersThree } from "@phosphor-icons/react"
import { useState, type FormEvent } from "react"
import { Link, useNavigate, useParams, useSearchParams } from "react-router"

import { api } from "@/api/client"
import type { PrefsPage } from "@/api/types"
import { Confirm } from "@/components/confirm"
import { PageBody, PageHeader } from "@/components/page"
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
import { fetchHome } from "@/lib/home"
import { refreshProducts } from "@/lib/products"
import { useApp } from "@/lib/store"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"

type ProjectTab = "preferences" | "access" | "danger"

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
      const res = await api.post<{ ok: boolean; notice: string }>(`/api/p/${encodeURIComponent(product)}/delete`, {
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
              This disconnects the project from the factory, removes its team access and Observer watches, and deletes the local clone inside the factory home. Remote GitHub repositories are never deleted.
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
            <input
              type="checkbox"
              checked={deleteConversations}
              onChange={(e) => setDeleteConversations(e.target.checked)}
              className="mt-0.5 rounded"
            />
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
  const page = usePage<PrefsPage>(`/api/p/${encodeURIComponent(product)}/preferences`)
  const [archiving, setArchiving] = useState(false)
  const [deleteOpen, setDeleteOpen] = useState(false)

  const archived = Boolean(page.data?.archived)

  const toggleArchive = async (next: boolean) => {
    setArchiving(true)
    try {
      const res = await api.post<{ ok: boolean; archived: boolean; notice: string }>(`/api/p/${encodeURIComponent(product)}/archive`, {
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
            {page.data?.archivedAt && (
              <p className="text-muted-foreground text-xs">Archived at {page.data.archivedAt}</p>
            )}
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
              Disconnects <span className="font-mono">{product}</span> from the factory, removes its team access and Observer targets, and removes its local clone inside the factory home. Remote GitHub repositories remain untouched.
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

export function PrefsPageView() {
  const { product = "" } = useParams()
  const [params, setParams] = useSearchParams()
  const detailed = useDetailed()
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)

  const rawTab = params.get("tab")
  const tab: ProjectTab =
    rawTab === "access" ? "access" : rawTab === "danger" && operator ? "danger" : "preferences"

  const selectTab = (next: ProjectTab) => {
    const nextParams = new URLSearchParams(params)
    if (next === "preferences") nextParams.delete("tab")
    else nextParams.set("tab", next)
    setParams(nextParams, { replace: true })
  }

  return (
    <PageBody>
      <PageHeader
        eyebrow={
          <span className="flex items-center gap-1.5">
            <Link to="/" className="hover:text-foreground rounded outline-none focus-visible:ring-2 focus-visible:ring-ring/50">
              Projects
            </Link>
            <span aria-hidden>/</span>
            <Link to={`/p/${encodeURIComponent(product)}`} className="hover:text-foreground rounded font-mono text-xs outline-none focus-visible:ring-2 focus-visible:ring-ring/50">
              {product}
            </Link>
          </span>
        }
        title="Project settings"
        description={`${product}: preferences, team access, and lifecycle controls.`}
        actions={tab === "preferences" ? <ViewSwitch /> : undefined}
      />

      <div role="tablist" aria-label="Project settings sections" className="mb-6 flex flex-wrap gap-2 border-b pb-3">
        <button
          type="button"
          role="tab"
          aria-selected={tab === "preferences"}
          onClick={() => selectTab("preferences")}
          className={cn(
            "focus-visible:ring-ring/50 inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-sm font-medium transition-colors outline-none focus-visible:ring-2",
            tab === "preferences" ? "bg-foreground text-background border-foreground" : "text-muted-foreground hover:bg-accent hover:text-foreground",
          )}
        >
          <GearSix className="size-4" aria-hidden /> Preferences
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={tab === "access"}
          onClick={() => selectTab("access")}
          className={cn(
            "focus-visible:ring-ring/50 inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-sm font-medium transition-colors outline-none focus-visible:ring-2",
            tab === "access" ? "bg-foreground text-background border-foreground" : "text-muted-foreground hover:bg-accent hover:text-foreground",
          )}
        >
          <UsersThree className="size-4" aria-hidden /> People & access
        </button>
        {operator && (
          <button
            type="button"
            role="tab"
            aria-selected={tab === "danger"}
            onClick={() => selectTab("danger")}
            className={cn(
              "focus-visible:ring-ring/50 inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-sm font-medium transition-colors outline-none focus-visible:ring-2",
              tab === "danger" ? "bg-destructive text-destructive-foreground border-destructive" : "text-danger hover:bg-destructive/10",
            )}
          >
            <Archive className="size-4" aria-hidden /> Danger zone
          </button>
        )}
      </div>

      {tab === "preferences" && <ProductPreferencesPanel key={product} product={product} detailed={detailed} />}
      {tab === "access" && (
        <div className="max-w-3xl">
          <ProductAccessPanel key={product} product={product} />
        </div>
      )}
      {tab === "danger" && operator && <ProjectDangerZone key={product} product={product} />}
    </PageBody>
  )
}
