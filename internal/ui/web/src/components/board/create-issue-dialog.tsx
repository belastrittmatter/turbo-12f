import { GithubLogo } from "@phosphor-icons/react"
import { useState, type SyntheticEvent } from "react"

import { api, ApiError } from "@/api/client"
import type { BoardAssignee } from "@/api/types"
import { AssigneeSelect } from "@/components/board/assignee-select"
import { LabelEditor } from "@/components/board/label-editor"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Textarea } from "@/components/optics/textarea"
import type { BoardMutation } from "@/lib/board"
import { projectApi } from "@/pages/project/shared"

export function CreateIssueDialog({
  open,
  onOpenChange,
  project,
  repository,
  assignees,
  knownLabels,
  onCreated,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  project: string
  repository: string
  assignees: BoardAssignee[]
  knownLabels: string[]
  onCreated: (result: BoardMutation) => void
}) {
  const [title, setTitle] = useState("")
  const [body, setBody] = useState("")
  const [labels, setLabels] = useState<string[]>([])
  const [assignee, setAssignee] = useState("")
  const [working, setWorking] = useState(false)
  const [error, setError] = useState("")

  const submit = async (e: SyntheticEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (title.trim() === "") {
      setError("Give the issue a title.")
      return
    }
    setWorking(true)
    setError("")
    try {
      const result = await api.post<BoardMutation>(projectApi(project, "board/issues"), { title, body, labels: labels.join(","), assignee })
      setTitle("")
      setBody("")
      setLabels([])
      setAssignee("")
      onCreated(result)
      onOpenChange(false)
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "The issue was not created. Try again.")
    } finally {
      setWorking(false)
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!working) onOpenChange(next)
      }}
    >
      <DialogPopup containerClassName="max-w-lg gap-5">
        <form onSubmit={(e) => void submit(e)} className="grid gap-4">
          <DialogHeader>
            <DialogTitle>Create issue</DialogTitle>
            <DialogDescription className="flex items-center gap-1.5">
              {repository ? (
                <>
                  <GithubLogo className="size-3.5 shrink-0" aria-hidden /> It lands in Backlog and is created on GitHub in {repository}.
                </>
              ) : (
                "It lands in Backlog. This project has no GitHub repository, so it stays on the board."
              )}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-1.5">
            <Label htmlFor="board-issue-title">Title</Label>
            <Input id="board-issue-title" value={title} onChange={(e) => setTitle(e.target.value)} maxLength={256} autoComplete="off" autoFocus aria-invalid={error !== "" && title.trim() === ""} />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="board-issue-body">Description</Label>
            <Textarea id="board-issue-body" value={body} onChange={(e) => setBody(e.target.value)} rows={5} placeholder="What should be true when this is done?" />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="board-issue-labels">Labels</Label>
            <LabelEditor id="board-issue-labels" value={labels} onChange={setLabels} suggestions={knownLabels} disabled={working} />
          </div>
          <div className="grid gap-1.5">
            <Label>Assignee</Label>
            <AssigneeSelect value={assignee} assignees={assignees} onChange={setAssignee} label="Assignee" disabled={working} className="w-full" />
          </div>
          {error && (
            <Alert variant="destructive">
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}
          <DialogFooter>
            <DialogClose render={<Button type="button" variant="outline" disabled={working} />}>Cancel</DialogClose>
            <Button type="submit" disabled={working}>
              {working ? "Creating…" : "Create issue"}
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  )
}
