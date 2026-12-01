import { Bug, ChatCircleText, GithubLogo, Lightbulb, type Icon } from "@phosphor-icons/react"
import { useId, useState, type KeyboardEvent, type SyntheticEvent } from "react"

import { api, ApiError } from "@/api/client"
import type { BoardAssignee, BoardTicketKind } from "@/api/types"
import { AssigneeSelect } from "@/components/board/assignee-select"
import { LabelEditor } from "@/components/board/label-editor"
import { AttachImagesButton, DraftImageStrip, ImagePreviewDialog, useDraftImages, type PreviewImage } from "@/components/image-attachments"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Textarea } from "@/components/optics/textarea"
import { ticketKinds, type BoardMutation } from "@/lib/board"
import { cn } from "@/lib/utils"
import { projectApi } from "@/pages/project/shared"
import { Tip } from "@/components/optics/tooltip"

const kindIcons: Record<BoardTicketKind, Icon> = { feedback: ChatCircleText, bug: Bug, feature: Lightbulb }

type Props = {
  open: boolean
  onOpenChange: (open: boolean) => void
  project: string
  repository: string
  /** A client reads plain words and files the ticket for the team to pick up; the team also sets labels and who has it. */
  view: "client" | "factory"
  assignees: BoardAssignee[]
  knownLabels: string[]
  onCreated: (result: BoardMutation) => void
}

/** A new ticket: what kind it is, what it says, and the screenshots that show it. It becomes a Backlog card and a GitHub issue. */
export function TicketDialog({ open, onOpenChange, project, repository, view, assignees, knownLabels, onCreated }: Props) {
  const client = view === "client"
  const [kind, setKind] = useState<BoardTicketKind>("feedback")
  const [title, setTitle] = useState("")
  const [body, setBody] = useState("")
  const [labels, setLabels] = useState<string[]>([])
  const [assignee, setAssignee] = useState("")
  const [working, setWorking] = useState(false)
  const [error, setError] = useState("")
  const [preview, setPreview] = useState<PreviewImage | null>(null)
  const shots = useDraftImages(working)
  const ids = useId()

  const submit = async (e?: SyntheticEvent) => {
    e?.preventDefault()
    if (working) return
    if (title.trim() === "") {
      setError(client ? "Give your ticket a title." : "Give the ticket a title.")
      return
    }
    setWorking(true)
    setError("")
    try {
      const form = new FormData()
      form.set("title", title)
      form.set("body", body)
      form.set("kind", kind)
      if (!client) {
        form.set("labels", labels.join(","))
        form.set("assignee", assignee)
      }
      for (const img of shots.images) form.append("images", img.file, img.name)
      const result = await api.post<BoardMutation>(projectApi(project, "board/issues"), form)
      setTitle("")
      setBody("")
      setLabels([])
      setAssignee("")
      setKind("feedback")
      shots.clearImages()
      onCreated(result)
      onOpenChange(false)
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "The ticket was not sent. Try again.")
    } finally {
      setWorking(false)
    }
  }

  const onKey = (e: KeyboardEvent<HTMLFormElement>) => {
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) void submit()
  }

  return (
    <>
      <Dialog
        open={open}
        onOpenChange={(next) => {
          if (working) return
          if (!next) setError("")
          onOpenChange(next)
        }}
      >
        <DialogPopup containerClassName="max-w-lg gap-5">
          <form onSubmit={(e) => void submit(e)} onKeyDown={onKey} className="grid gap-4" {...shots.dropProps}>
            <DialogHeader>
              <DialogTitle>New ticket</DialogTitle>
              <DialogDescription className="flex items-start gap-1.5 text-pretty">
                {repository ? (
                  <>
                    <GithubLogo className="mt-0.5 size-3.5 shrink-0" aria-hidden />
                    <span>{client ? "The team sees it on the board and picks it up. It is also opened as an issue" : "It lands in Backlog and is opened as an issue"} in {repository}.</span>
                  </>
                ) : client ? (
                  "The team sees it on the board and picks it up."
                ) : (
                  "It lands in Backlog. This project has no GitHub repository, so it stays on the board."
                )}
              </DialogDescription>
            </DialogHeader>
            <fieldset className="grid gap-1.5">
              <legend className="mb-1.5 text-sm leading-none font-medium">What kind is it?</legend>
              <div role="radiogroup" aria-label="Kind of ticket" className="grid grid-cols-3 gap-2">
                {ticketKinds.map((k) => {
                  const Glyph = kindIcons[k.value]
                  const on = kind === k.value
                  return (
                    <Tip key={k.value} label={k.hint}>
                      <button
                        type="button"
                        role="radio"
                        aria-checked={on}
                        disabled={working}
                        onClick={() => setKind(k.value)}
                        className={cn(
                          "focus-visible:ring-ring/50 flex items-center justify-center gap-1.5 rounded-lg border px-2 py-2 text-sm font-medium outline-none focus-visible:ring-2",
                          on ? "border-primary bg-primary/10 text-foreground" : "text-muted-foreground hover:text-foreground",
                        )}
                      >
                        <Glyph className="size-4" weight={on ? "fill" : "regular"} aria-hidden /> {k.label}
                      </button>
                    </Tip>
                  )
                })}
              </div>
            </fieldset>
            <div className="grid gap-1.5">
              <Label htmlFor={`${ids}-title`}>Title</Label>
              <Input id={`${ids}-title`} value={title} onChange={(e) => setTitle(e.target.value)} maxLength={256} autoComplete="off" autoFocus aria-invalid={error !== "" && title.trim() === ""} />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor={`${ids}-body`}>Description</Label>
              <Textarea
                id={`${ids}-body`}
                value={body}
                onChange={(e) => setBody(e.target.value)}
                onPaste={shots.onPaste}
                rows={5}
                placeholder={client ? "What should be different, and why does it matter?" : "What should be true when this is done?"}
              />
            </div>
            <div className="grid gap-2">
              <div className="flex flex-wrap items-center gap-x-2">
                <Label>Screenshots</Label>
                <span className="text-muted-foreground text-xs">Optional. Paste, drop or choose up to five images.</span>
              </div>
              <DraftImageStrip images={shots.images} disabled={working} onRemove={shots.removeImage} onPreview={setPreview} />
              <div className="-ml-2">
                <AttachImagesButton disabled={working} count={shots.images.length} onFiles={shots.addFiles} />
              </div>
            </div>
            {!client && (
              <>
                <div className="grid gap-1.5">
                  <Label htmlFor={`${ids}-labels`}>Labels</Label>
                  <LabelEditor id={`${ids}-labels`} value={labels} onChange={setLabels} suggestions={knownLabels} disabled={working} />
                </div>
                <div className="grid gap-1.5">
                  <Label>Assignee</Label>
                  <AssigneeSelect value={assignee} assignees={assignees} onChange={setAssignee} label="Assignee" disabled={working} className="w-full" />
                </div>
              </>
            )}
            {error && (
              <Alert variant="destructive">
                <AlertDescription>{error}</AlertDescription>
              </Alert>
            )}
            <DialogFooter>
              <DialogClose render={<Button type="button" variant="outline" disabled={working} />}>Cancel</DialogClose>
              <Button type="submit" disabled={working}>
                {working ? "Sending…" : client ? "Send ticket" : "Create ticket"}
              </Button>
            </DialogFooter>
          </form>
        </DialogPopup>
      </Dialog>
      <ImagePreviewDialog image={preview} onClose={() => setPreview(null)} />
    </>
  )
}
