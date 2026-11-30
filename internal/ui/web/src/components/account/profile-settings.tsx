import { ShieldCheck } from "@phosphor-icons/react"
import { useEffect, useState, type FormEvent } from "react"

import { api } from "@/api/client"
import type { AccountSettingsPage, HandleCheck } from "@/api/types"
import { PictureEditor } from "@/components/account/avatar-editor"
import { SettingsGroup } from "@/components/account/settings-group"
import { Avatar } from "@/components/avatar"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { formatTime } from "@/lib/format"
import { useApp } from "@/lib/store"

/** Who you are to your teammates: a name, a handle to be invited by, and the email you sign in with. */
export function ProfileSettings({ d, refetch }: { d: AccountSettingsPage; refetch: () => void }) {
  const setSession = useApp((s) => s.setSession)
  const [name, setName] = useState(d.displayName ?? "")
  const [handle, setHandle] = useState(d.handle ?? "")
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState("")

  const cleanHandle = handle.trim().replace(/^@/, "").toLowerCase()
  const handleChanged = cleanHandle !== (d.handle ?? "")
  const dirty = name.trim() !== (d.displayName ?? "") || handleChanged
  const [check, setCheck] = useState<HandleCheck | null>(null)

  // Ask while the person types, after a short pause, whether the handle is free.
  useEffect(() => {
    if (!handleChanged || cleanHandle === "") {
      setCheck(null)
      return
    }
    const ctl = new AbortController()
    const timer = setTimeout(() => {
      api.get<HandleCheck>(`/api/account/handle-check?handle=${encodeURIComponent(cleanHandle)}`, ctl.signal).then(setCheck, () => undefined)
    }, 300)
    return () => {
      clearTimeout(timer)
      ctl.abort()
    }
  }, [cleanHandle, handleChanged])

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setSaving(true)
    setError("")
    try {
      const res = await api.post<{ notice: string; displayName: string; handle: string }>("/api/account/general", { displayName: name.trim(), handle: cleanHandle })
      toast.success(res.notice)
      setName(res.displayName)
      setHandle(res.handle)
      setSession(await api.session())
      refetch()
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not save your details.")
    } finally {
      setSaving(false)
    }
  }

  return (
    <SettingsGroup id="you" title="You" description="What teammates see when they add you to a team.">
      <div className="mb-6 flex items-center gap-3">
        <Avatar descriptor={d.avatar} label={d.displayName || d.email} className="size-14 text-lg" />
        <div className="min-w-0">
          <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
            <span className="truncate">{d.displayName || d.email}</span>
            {d.operator && (
              <Badge variant="secondary" className="gap-1">
                <ShieldCheck className="size-3" aria-hidden /> Operator
              </Badge>
            )}
          </p>
          <p className="text-muted-foreground text-sm">Member since {formatTime(d.created)}</p>
        </div>
        <PictureEditor
          path="/api/account/avatar"
          current={d.avatar}
          label={d.displayName || d.email}
          noun="avatar"
          onSaved={() => {
            void api.session().then(setSession)
            refetch()
          }}
        />
      </div>
      <form onSubmit={(e) => void submit(e)} className="grid max-w-md gap-4">
        <div className="grid gap-1.5">
          <Label htmlFor="settings-name">Name</Label>
          <Input id="settings-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="How teammates see you" maxLength={120} autoComplete="name" />
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="settings-handle">Handle</Label>
          <div className="relative">
            <span aria-hidden className="text-muted-foreground pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 font-mono text-sm">
              @
            </span>
            <Input
              id="settings-handle"
              value={handle.replace(/^@/, "")}
              onChange={(e) => setHandle(e.target.value)}
              placeholder="your-handle"
              className="pl-7 font-mono"
              maxLength={30}
              autoComplete="off"
              aria-describedby="settings-handle-help"
            />
          </div>
          <p id="settings-handle-help" className="text-muted-foreground text-sm">
            2–30 lowercase letters, digits, hyphens or underscores. It is unique, and teammates can invite you with it instead of your email.
          </p>
          {handleChanged && check && cleanHandle !== "" && (
            <p role="status" className={check.ok ? "text-success text-sm" : "text-danger text-sm"}>
              {check.ok ? `@${check.handle} is free.` : check.reason}{" "}
              {!check.ok && check.suggestion && (
                <button type="button" className="text-foreground underline underline-offset-4" onClick={() => setHandle(check.suggestion ?? "")}>
                  Use @{check.suggestion}
                </button>
              )}
            </p>
          )}
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="settings-email">Email</Label>
          <Input id="settings-email" value={d.email} readOnly disabled />
          <p className="text-muted-foreground text-sm">Your email is how you sign in. It cannot be changed here.</p>
        </div>
        {error && (
          <p role="alert" className="text-danger text-sm">
            {error}
          </p>
        )}
        <div>
          <Button type="submit" disabled={saving || !dirty || (handleChanged && cleanHandle !== "" && check?.ok === false)}>
            {saving ? "Saving…" : "Save changes"}
          </Button>
        </div>
      </form>
    </SettingsGroup>
  )
}
