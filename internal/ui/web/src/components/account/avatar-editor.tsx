import { Camera, Trash, UploadSimple } from "@phosphor-icons/react"
import { useRef, useState } from "react"

import { api } from "@/api/client"
import { Avatar } from "@/components/avatar"
import { Button } from "@/components/optics/button"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle, DialogTrigger } from "@/components/optics/dialog"
import { toast } from "@/components/optics/sonner"
import { AVATAR_PRESETS, presetLabels } from "@/lib/avatar"
import { refreshPeople } from "@/lib/people"
import { cn } from "@/lib/utils"

const MAX_BYTES = 4 * 1024 * 1024

/**
 * Change a person's avatar or a team's icon: upload a picture, choose a generated one, or go back to the initials.
 * `path` is where the choice is posted; `current` is the descriptor now.
 */
export function PictureEditor({
  path,
  current,
  label,
  square = false,
  noun,
  onSaved,
  trigger,
}: {
  path: string
  current: string | undefined
  label: string
  square?: boolean
  noun: "avatar" | "icon"
  onSaved: () => void
  trigger?: React.ReactElement
}) {
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const input = useRef<HTMLInputElement>(null)

  const save = async (form: FormData | Record<string, string>) => {
    setBusy(true)
    setError("")
    try {
      const res = await api.post<{ notice?: string }>(path, form)
      toast.success(res.notice ?? "Saved.")
      void refreshPeople()
      onSaved()
      setOpen(false)
    } catch (err) {
      setError(err instanceof Error ? err.message : "That did not go through.")
    } finally {
      setBusy(false)
    }
  }

  const pick = (file: File | undefined) => {
    if (!file) return
    if (file.size > MAX_BYTES) {
      setError("That picture is too large; use one under 4 MB.")
      return
    }
    const form = new FormData()
    form.set("file", file)
    void save(form)
  }

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger
        render={
          trigger ?? (
            <Button type="button" variant="outline" size="sm">
              <Camera aria-hidden /> Change {noun}
            </Button>
          )
        }
      />
      <DialogPopup containerClassName="max-w-md gap-4">
        <DialogHeader>
          <DialogTitle>Change {noun}</DialogTitle>
          <DialogDescription>Upload a picture (PNG, JPEG or GIF, under 4 MB; it is cropped to a square) or choose one the factory draws.</DialogDescription>
        </DialogHeader>
        <div className="flex items-center gap-4">
          <Avatar descriptor={current} label={label} square={square} className="size-16 text-xl" />
          <div className="flex flex-wrap gap-2">
            <input ref={input} type="file" accept="image/png,image/jpeg,image/gif" className="sr-only" aria-label={`Upload ${noun === "icon" ? "an icon" : "an avatar"}`} onChange={(e) => pick(e.target.files?.[0])} />
            <Button type="button" disabled={busy} onClick={() => input.current?.click()}>
              <UploadSimple aria-hidden /> Upload a picture
            </Button>
            {current && (
              <Button type="button" variant="ghost" disabled={busy} onClick={() => void save({ clear: "1" })}>
                <Trash aria-hidden /> Remove
              </Button>
            )}
          </div>
        </div>
        <div>
          <p className="text-muted-foreground mb-2 text-sm">Or choose one</p>
          <ul className="grid grid-cols-6 gap-2" aria-label={`Generated ${noun}s`}>
            {AVATAR_PRESETS.map((name) => {
              const descriptor = `preset:${name}`
              const on = current === descriptor
              return (
                <li key={name}>
                  <button
                    type="button"
                    aria-label={presetLabels[name]}
                    aria-pressed={on}
                    disabled={busy}
                    onClick={() => void save({ preset: name })}
                    className={cn("focus-visible:ring-ring/50 block rounded-full outline-none focus-visible:ring-2", square && "rounded-md", on && "ring-primary ring-2 ring-offset-2 ring-offset-background")}
                  >
                    <Avatar descriptor={descriptor} label={label} square={square} className="size-10" />
                  </button>
                </li>
              )
            })}
          </ul>
        </div>
        {error && (
          <p role="alert" className="text-danger text-sm">
            {error}
          </p>
        )}
        <DialogFooter>
          <DialogClose render={<Button type="button" variant="outline" />}>Done</DialogClose>
        </DialogFooter>
      </DialogPopup>
    </Dialog>
  )
}
