import { useId, useState, type FormEvent, type ReactElement } from "react"

import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/optics/alert-dialog"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"

type Field = { label: string; placeholder?: string; pattern?: string; hint?: string }

export function Confirm({
  trigger,
  title,
  description,
  confirmLabel,
  destructive = false,
  field,
  disabled = false,
  onConfirm,
}: {
  trigger: ReactElement
  title: string
  description: string
  confirmLabel: string
  destructive?: boolean
  field?: Field
  disabled?: boolean
  onConfirm: (value: string) => Promise<boolean>
}) {
  const [open, setOpen] = useState(false)
  const [value, setValue] = useState("")
  const [working, setWorking] = useState(false)
  const inputId = useId()

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setWorking(true)
    const ok = await onConfirm(value.trim())
    setWorking(false)
    if (ok) {
      setOpen(false)
      setValue("")
    }
  }

  return (
    <AlertDialog open={open} onOpenChange={setOpen}>
      <AlertDialogTrigger render={trigger} disabled={disabled} />
      <AlertDialogContent role="alertdialog">
        <form onSubmit={(e) => void submit(e)} className="grid gap-6">
          <AlertDialogHeader>
            <AlertDialogTitle>{title}</AlertDialogTitle>
            <AlertDialogDescription>{description}</AlertDialogDescription>
          </AlertDialogHeader>
          {field && (
            <div className="grid gap-1.5">
              <Label htmlFor={inputId}>{field.label}</Label>
              <Input
                id={inputId}
                value={value}
                onChange={(e) => setValue(e.target.value)}
                placeholder={field.placeholder}
                pattern={field.pattern}
                required
                autoComplete="off"
              />
              {field.hint && <p className="text-muted-foreground text-xs">{field.hint}</p>}
            </div>
          )}
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <Button type="submit" variant={destructive ? "destructive" : "default"} disabled={working}>
              {confirmLabel}
            </Button>
          </AlertDialogFooter>
        </form>
      </AlertDialogContent>
    </AlertDialog>
  )
}
