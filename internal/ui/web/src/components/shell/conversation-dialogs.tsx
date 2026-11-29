import { useState, type FormEvent } from "react"

import { AlertDialog, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from "@/components/optics/alert-dialog"
import { Button } from "@/components/optics/button"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Input } from "@/components/optics/input"
import type { ConversationActions } from "@/lib/conversation-actions"
import { plainTitle } from "@/lib/text"

export function RenameDialog({ id, title: current, onClose, actions }: { id: string; title: string; onClose: () => void; actions: ConversationActions }) {
  const [title, setTitle] = useState(() => plainTitle(current))
  const [working, setWorking] = useState(false)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setWorking(true)
    const ok = await actions.rename(id, title)
    setWorking(false)
    if (ok) onClose()
  }
  return (
    <Dialog open onOpenChange={(next) => { if (!working && !next) onClose() }}>
      <DialogPopup containerClassName="max-w-md gap-5">
        <form onSubmit={(e) => void submit(e)} className="grid gap-5">
          <DialogHeader>
            <DialogTitle>Rename conversation</DialogTitle>
            <DialogDescription>Leave it empty to go back to the title the factory chose.</DialogDescription>
          </DialogHeader>
          <Input value={title} onChange={(e) => setTitle(e.target.value)} aria-label="Conversation title" maxLength={120} autoComplete="off" autoFocus />
          <DialogFooter>
            <DialogClose render={<Button type="button" variant="outline" disabled={working} />}>Cancel</DialogClose>
            <Button type="submit" disabled={working}>
              Save
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  )
}

export function DeleteDialog({ id, title, project, onClose, actions }: { id: string; title: string; project: string; onClose: () => void; actions: ConversationActions }) {
  const [working, setWorking] = useState(false)
  const submit = async () => {
    setWorking(true)
    const ok = await actions.remove(id, project)
    setWorking(false)
    if (ok) onClose()
  }
  return (
    <AlertDialog open onOpenChange={(next) => { if (!working && !next) onClose() }}>
      <AlertDialogContent role="alertdialog">
        <AlertDialogHeader>
          <AlertDialogTitle>Delete this conversation?</AlertDialogTitle>
          <AlertDialogDescription>
            “{plainTitle(title)}” and everything the factory recorded for it are removed for good. A released conversation cannot be deleted; archive it instead.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={working}>Cancel</AlertDialogCancel>
          <Button type="button" variant="destructive" disabled={working} onClick={() => void submit()}>
            Delete
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
