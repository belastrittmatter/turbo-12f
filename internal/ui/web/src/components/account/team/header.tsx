import { PencilSimple } from "@phosphor-icons/react"
import { useEffect, useRef, useState, type FormEvent } from "react"

import { api } from "@/api/client"
import type { TeamPage } from "@/api/types"
import { PictureEditor } from "@/components/account/avatar-editor"
import { TeamIcon } from "@/components/avatar"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { PageHeader } from "@/components/page"

export function TeamHeader({ d, syncAfterMutation }: { d: TeamPage; syncAfterMutation: () => Promise<void> }) {
  const [editing, setEditing] = useState(false)
  const [name, setName] = useState(d.name)
  const [description, setDescription] = useState(d.description ?? "")
  const [saving, setSaving] = useState(false)
  const nameInput = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (editing) nameInput.current?.focus({ preventScroll: true })
  }, [editing])

  const start = () => {
    setName(d.name)
    setDescription(d.description ?? "")
    setEditing(true)
  }

  const save = async (e: FormEvent) => {
    e.preventDefault()
    setSaving(true)
    try {
      const res = await api.post<{ notice?: string }>(`/api/t/${encodeURIComponent(d.slug)}`, { name: name.trim(), description: description.trim() })
      toast.success(res.notice ?? "Saved team settings.")
      setEditing(false)
      await syncAfterMutation()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not save team settings.")
    } finally {
      setSaving(false)
    }
  }

  if (!editing) {
    return (
      <PageHeader
        title={
          <span className="flex items-center gap-3">
            <TeamIcon icon={d.icon} name={d.name} className="size-9 text-sm" />
            <span className="min-w-0 truncate">{d.name}</span>
          </span>
        }
        description={d.description}
        actions={
          d.canManage && (
            <Button type="button" variant="outline" onClick={start}>
              <PencilSimple aria-hidden /> Edit name and description
            </Button>
          )
        }
      />
    )
  }

  return (
    <header className="mb-6">
      <form onSubmit={(e) => void save(e)} className="grid max-w-2xl gap-3 pb-5">
        <div className="grid gap-1.5">
          <Label htmlFor="team-edit-name">Team name</Label>
          <div className="flex items-center gap-3">
            <TeamIcon icon={d.icon} name={name || d.name} className="size-11 text-base" />
            <Input id="team-edit-name" value={name} onChange={(e) => setName(e.target.value)} disabled={saving} required maxLength={60} ref={nameInput} className="h-11 flex-1 text-xl font-semibold" />
            <PictureEditor path={`/api/t/${encodeURIComponent(d.slug)}/icon`} current={d.icon} label={name || d.name} square noun="icon" onSaved={() => void syncAfterMutation()} />
          </div>
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="team-edit-desc">Description</Label>
          <Input id="team-edit-desc" value={description} onChange={(e) => setDescription(e.target.value)} disabled={saving} placeholder="What the team builds" />
        </div>
        <div className="flex flex-wrap gap-2">
          <Button type="submit" disabled={saving || !name.trim() || (name.trim() === d.name && description.trim() === (d.description ?? ""))}>
            Save changes
          </Button>
          <Button type="button" variant="ghost" disabled={saving} onClick={() => setEditing(false)}>
            Cancel
          </Button>
        </div>
      </form>
      <div className="turbo-plum-divider" aria-hidden />
    </header>
  )
}
