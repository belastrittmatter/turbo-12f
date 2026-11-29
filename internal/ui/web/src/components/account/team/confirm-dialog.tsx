import { useState, type FormEvent } from "react"

import { AlertDialog, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from "@/components/optics/alert-dialog"
import { Button } from "@/components/optics/button"
import { Spinner } from "@/components/optics/spinner"

/**
 * A confirmation that is opened by code, for actions that live in a menu: the menu closes and unmounts, so the dialog cannot be
 * a child of its item. `Confirm` is the same dialog with its own trigger button.
 */
export function ConfirmDialog({
  open,
  onOpenChange,
  title,
  description,
  confirmLabel,
  destructive = false,
  onConfirm,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  description: string
  confirmLabel: string
  destructive?: boolean
  onConfirm: () => Promise<boolean>
}) {
  const [working, setWorking] = useState(false)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (working) return
    setWorking(true)
    try {
      if (await onConfirm()) onOpenChange(false)
    } finally {
      setWorking(false)
    }
  }

  return (
    <AlertDialog open={open} onOpenChange={(next) => !working && onOpenChange(next)}>
      <AlertDialogContent role="alertdialog">
        <form onSubmit={(e) => void submit(e)} className="grid gap-6">
          <AlertDialogHeader>
            <AlertDialogTitle>{title}</AlertDialogTitle>
            <AlertDialogDescription>{description}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={working}>Cancel</AlertDialogCancel>
            <Button type="submit" variant={destructive ? "destructive" : "default"} disabled={working} aria-busy={working}>
              {working && <Spinner size="size-4" aria-hidden />}
              {confirmLabel}
            </Button>
          </AlertDialogFooter>
        </form>
      </AlertDialogContent>
    </AlertDialog>
  )
}
