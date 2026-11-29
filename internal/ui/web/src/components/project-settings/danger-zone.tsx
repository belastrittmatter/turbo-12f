import { Archive, Trash } from "@phosphor-icons/react"
import { useState, type FormEvent, type ReactNode } from "react"
import { useNavigate } from "react-router"

import { api } from "@/api/client"
import { Confirm } from "@/components/confirm"
import { Button } from "@/components/optics/button"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { fetchHome } from "@/lib/home"
import { refreshProjects } from "@/lib/projects"
import { projectApi } from "@/pages/project/shared"

function DeleteProjectDialog({ project, open, onOpenChange }: { project: string; open: boolean; onOpenChange: (open: boolean) => void }) {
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
    if (confirmName.trim() !== project) {
      setError(`Type "${project}" to confirm deletion.`)
      return
    }
    setBusy(true)
    setError("")
    try {
      const res = await api.post<{ ok: boolean; notice: string }>(`${projectApi(project)}/delete`, {
        confirmName: confirmName.trim(),
        deleteConversations: deleteConversations ? "1" : "0",
      })
      toast.success(res.notice)
      await Promise.all([fetchHome().catch(() => undefined), refreshProjects()])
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
            <DialogTitle className="text-danger">Delete {project}</DialogTitle>
            <DialogDescription>
              This disconnects the project from the factory, removes its team access, Observer watches and environment variables, and deletes the local clone inside the factory home. Remote GitHub
              repositories are never deleted.
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-1.5">
            <Label htmlFor="delete-confirm-name">
              Type <span className="font-mono font-semibold">{project}</span> to confirm
            </Label>
            <Input
              id="delete-confirm-name"
              value={confirmName}
              onChange={(e) => {
                setConfirmName(e.target.value)
                setError("")
              }}
              placeholder={project}
              autoComplete="off"
              className="font-mono text-sm"
            />
          </div>
          <label className="flex items-start gap-2 text-sm">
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
            <Button type="submit" variant="destructive" disabled={busy || confirmName.trim() !== project}>
              {busy ? "Deleting…" : "Delete project"}
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  )
}

function DangerRow({ title, description, action }: { title: string; description: ReactNode; action: ReactNode }) {
  return (
    <li className="flex flex-wrap items-center justify-between gap-x-8 gap-y-3 py-4">
      <div className="min-w-0 flex-1 basis-80">
        <p className="text-sm font-medium">{title}</p>
        <p className="text-muted-foreground mt-0.5 text-sm text-pretty">{description}</p>
      </div>
      {action}
    </li>
  )
}

/** Archive and delete: last on the page, set apart, and every button says exactly what it does. */
export function DangerZone({ project, archived, archivedAt, onChanged }: { project: string; archived: boolean; archivedAt?: string; onChanged: () => void }) {
  const [archiving, setArchiving] = useState(false)
  const [deleteOpen, setDeleteOpen] = useState(false)

  const toggleArchive = async (next: boolean) => {
    setArchiving(true)
    try {
      const res = await api.post<{ ok: boolean; archived: boolean; notice: string }>(`${projectApi(project)}/archive`, { archived: next ? "1" : "0" })
      toast.success(res.notice)
      await Promise.all([fetchHome().catch(() => undefined), refreshProjects()])
      onChanged()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not update archive status.")
    } finally {
      setArchiving(false)
    }
  }

  return (
    <>
      <ul className="border-danger/40 max-w-3xl divide-y border-y">
        <DangerRow
          title={archived ? "Restore this project" : "Archive this project"}
          description={
            archived
              ? `Put it back in the sidebar and project picker so people can open new conversations again.${archivedAt ? ` Archived ${archivedAt}.` : ""}`
              : "Hide it from the sidebar and project picker. Conversations and repository files stay, and you can restore it any time."
          }
          action={
            archived ? (
              <Button type="button" variant="outline" disabled={archiving} onClick={() => void toggleArchive(false)}>
                <Archive aria-hidden /> {archiving ? "Restoring…" : "Restore project"}
              </Button>
            ) : (
              <Confirm
                trigger={
                  <Button type="button" variant="outline" disabled={archiving}>
                    <Archive aria-hidden /> Archive project
                  </Button>
                }
                title={`Archive ${project}?`}
                description="It disappears from your active sidebar and project picker until restored. No conversations or repository files are deleted."
                confirmLabel="Archive project"
                onConfirm={async () => {
                  await toggleArchive(true)
                  return true
                }}
              />
            )
          }
        />
        <DangerRow
          title="Delete this project"
          description={
            <>
              Disconnects <span className="font-mono">{project}</span> from the factory and removes its team access, Observer targets, environment variables and local clone. Repositories on GitHub are
              not touched. This cannot be undone.
            </>
          }
          action={
            <Button type="button" variant="destructive" onClick={() => setDeleteOpen(true)}>
              <Trash aria-hidden /> Delete project
            </Button>
          }
        />
      </ul>
      <DeleteProjectDialog project={project} open={deleteOpen} onOpenChange={setDeleteOpen} />
    </>
  )
}
