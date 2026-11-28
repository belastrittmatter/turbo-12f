import { useId, useRef, useState, type FormEvent, type ReactElement } from "react"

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
import { Spinner } from "@/components/optics/spinner"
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
  const inFlight = useRef(false)
  const inputId = useId()

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (disabled || inFlight.current) return
    inFlight.current = true
    setWorking(true)
    try {
      if (await onConfirm(value.trim())) {
        setOpen(false)
        setValue("")
      }
    } finally {
      inFlight.current = false
      setWorking(false)
    }
  }

  return (
    <AlertDialog open={open} onOpenChange={(next) => { if (!inFlight.current) setOpen(next) }}>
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
            <AlertDialogCancel disabled={working}>Cancel</AlertDialogCancel>
            <Button type="submit" variant={destructive ? "destructive" : "default"} disabled={disabled || working} aria-busy={working}>
              {working && <Spinner size="size-4" aria-hidden />}
              {confirmLabel}
            </Button>
          </AlertDialogFooter>
        </form>
      </AlertDialogContent>
    </AlertDialog>
  )
}
