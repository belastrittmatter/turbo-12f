import { PencilSimple } from "@phosphor-icons/react"
import { useEffect, useRef, useState, type FormEvent } from "react"
import { Link } from "react-router"

import { api } from "@/api/client"
import type { TeamPage } from "@/api/types"
import { PictureEditor } from "@/components/account/avatar-editor"
import { TeamIcon } from "@/components/avatar"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { PageHeader } from "@/components/page"
import { cn } from "@/lib/utils"

/** The team's name and what it is for. Owners rename it behind one edit button; nobody sees a form until they ask for it. */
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

export type TeamTab = "overview" | "people"

/** Two destinations, one underline: the page you are on. */
export function TeamTabs({ slug, active }: { slug: string; active: TeamTab }) {
  const base = `/t/${encodeURIComponent(slug)}`
  const tabs: { id: TeamTab; label: string; to: string }[] = [
    { id: "overview", label: "Overview", to: base },
    { id: "people", label: "People", to: `${base}/people` },
  ]
  return (
    <div role="tablist" aria-label="Team sections" className="mb-6 flex gap-6 border-b">
      {tabs.map((t) => (
        <Link
          key={t.id}
          to={t.to}
          replace
          role="tab"
          aria-selected={active === t.id}
          className={cn(
            "focus-visible:ring-ring/50 -mb-px rounded-t border-b-2 px-0.5 py-2 text-sm font-medium transition-colors outline-none focus-visible:ring-2",
            active === t.id ? "border-primary text-foreground" : "text-muted-foreground hover:text-foreground border-transparent",
          )}
        >
          {t.label}
        </Link>
      ))}
    </div>
  )
}
