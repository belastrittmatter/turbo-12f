import { PencilSimple } from "@phosphor-icons/react"
import { useState, type FormEvent } from "react"

import { api } from "@/api/client"
import type { PersonProfile } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle, DialogTrigger } from "@/components/optics/dialog"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { Textarea } from "@/components/optics/textarea"

/** Change your bio and choose the projects pinned to your page. */
export function EditProfile({ profile, onSaved }: { profile: PersonProfile; onSaved: () => void }) {
  const [open, setOpen] = useState(false)
  const [bio, setBio] = useState(profile.bio)
  const [pinned, setPinned] = useState<string[]>(profile.pinned.map((p) => p.name))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const options = profile.pinnable ?? []
  const full = pinned.length >= profile.limits.pinned

  const change = (next: boolean) => {
    if (next) {
      setBio(profile.bio)
      setPinned(profile.pinned.map((p) => p.name))
      setError("")
    }
    setOpen(next)
  }

  const toggle = (name: string) => setPinned((cur) => (cur.includes(name) ? cur.filter((n) => n !== name) : [...cur, name]))

  const save = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError("")
    try {
      const res = await api.post<{ notice?: string }>("/api/account/public-profile", { bio: bio.trim(), pinned })
      toast.success(res.notice ?? "Profile saved.")
      setOpen(false)
      onSaved()
    } catch (err) {
      setError(err instanceof Error ? err.message : "That did not go through.")
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={change}>
      <DialogTrigger
        render={
          <Button type="button" variant="outline">
            <PencilSimple aria-hidden /> Edit profile
          </Button>
        }
      />
      <DialogPopup containerClassName="max-w-lg gap-4">
        <form onSubmit={(e) => void save(e)} className="grid gap-4">
          <DialogHeader>
            <DialogTitle>Edit profile</DialogTitle>
            <DialogDescription>Everyone in the factory can read your bio. Pinned projects show only to people who can open them.</DialogDescription>
          </DialogHeader>
          <div className="grid gap-1.5">
            <Label htmlFor="profile-bio">Bio</Label>
            <Textarea id="profile-bio" value={bio} onChange={(e) => setBio(e.target.value)} maxLength={profile.limits.bio} rows={2} disabled={busy} placeholder="What you build, in a line" aria-describedby="profile-bio-count" />
            <p id="profile-bio-count" className="text-muted-foreground text-right text-xs tabular-nums">
              {bio.length} / {profile.limits.bio}
            </p>
          </div>
          <fieldset className="grid gap-2" disabled={busy}>
            <legend className="mb-1 text-sm font-medium">
              Pinned projects <span className="text-muted-foreground font-normal">({pinned.length} of {profile.limits.pinned})</span>
            </legend>
            {options.length === 0 ? (
              <p className="text-muted-foreground text-sm">You have no projects to pin yet.</p>
            ) : (
              <ul className="grid max-h-56 gap-1 overflow-y-auto">
                {options.map((name) => {
                  const on = pinned.includes(name)
                  return (
                    <li key={name}>
                      <label className="hover:bg-accent flex items-center gap-2.5 rounded-md px-2 py-1.5 text-sm">
                        <input type="checkbox" checked={on} disabled={!on && full} onChange={() => toggle(name)} className="accent-primary size-4 shrink-0 rounded" />
                        <span className="min-w-0 truncate">{name}</span>
                      </label>
                    </li>
                  )
                })}
              </ul>
            )}
            {full && <p className="text-muted-foreground text-xs">That is the most you can pin. Unpin one to choose another.</p>}
          </fieldset>
          {error && (
            <p role="alert" className="text-danger text-sm">
              {error}
            </p>
          )}
          <DialogFooter>
            <DialogClose render={<Button type="button" variant="outline" disabled={busy} />}>Cancel</DialogClose>
            <Button type="submit" disabled={busy}>
              Save profile
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  )
}
