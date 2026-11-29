import { Eye, PlugsConnected, Trash, WarningCircle } from "@phosphor-icons/react"
import { Link } from "react-router"

import { api } from "@/api/client"
import type { AccountSettingsPage } from "@/api/types"
import { SettingsGroup, SettingsRow, SettingsRows } from "@/components/account/settings-group"
import { Confirm } from "@/components/confirm"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { toast } from "@/components/optics/sonner"
import { useApp } from "@/lib/store"

const escapeRegExp = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")

/** The factory's own tools for an Operator, one click away from where they already are. */
export function OperatorTools() {
  return (
    <SettingsGroup id="operator" title="Factory" description="Only Operators see this.">
      <SettingsRows label="Factory tools">
        <SettingsRow
          title="Connections"
          description="GitHub and the AI tools your projects run on."
          action={
            <Button render={<Link to="/connections" />} variant="outline" size="sm">
              <PlugsConnected aria-hidden /> Open connections
            </Button>
          }
        />
        <SettingsRow
          title="Observer"
          description="Answers routine questions for you and shows what it decided."
          action={
            <Button render={<Link to="/observer" />} variant="outline" size="sm">
              <Eye aria-hidden /> Open Observer
            </Button>
          }
        />
      </SettingsRows>
    </SettingsGroup>
  )
}

/** Deleting the account is last on the page and plain about what goes. */
export function DeleteAccount({ d, refetch }: { d: AccountSettingsPage; refetch: () => void }) {
  const setSession = useApp((s) => s.setSession)
  const expected = d.handle ? `@${d.handle}` : d.email
  const blocked = d.deleteBlockers.length > 0

  const deleteAccount = async (typed: string): Promise<boolean> => {
    try {
      await api.post<{ notice: string }>("/api/account/delete", { confirm: typed })
      toast.success("Your account was deleted.")
      setSession(await api.session())
      return true
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not delete your account.")
      refetch()
      return false
    }
  }

  return (
    <SettingsGroup id="delete" title="Delete account" description="This cannot be undone.">
      <p className="text-muted-foreground mb-4 text-sm text-pretty">
        Removes your account, your team and project memberships, your Observer profile and every session. Conversations you opened stay with their projects.
      </p>
      {blocked && (
        <Alert variant="destructive" className="mb-4">
          <WarningCircle aria-hidden />
          <AlertTitle>You cannot delete your account yet</AlertTitle>
          <AlertDescription>
            <ul className="list-disc space-y-1 pl-4">
              {d.deleteBlockers.map((msg) => (
                <li key={msg}>{msg}</li>
              ))}
            </ul>
            {d.teams.some((t) => t.canManage) && (
              <div className="mt-2 flex flex-wrap gap-2">
                {d.teams
                  .filter((t) => t.role === "owner")
                  .map((t) => (
                    <Button key={t.slug} render={<Link to={`/t/${encodeURIComponent(t.slug)}/people`} />} variant="outline" size="sm">
                      Open {t.name} people
                    </Button>
                  ))}
              </div>
            )}
          </AlertDescription>
        </Alert>
      )}
      <Confirm
        trigger={
          <Button type="button" variant="destructive" disabled={blocked}>
            <Trash aria-hidden /> Delete account
          </Button>
        }
        title="Delete your account?"
        description="This permanently removes your account and memberships. You will be signed out everywhere."
        confirmLabel="Delete my account"
        destructive
        field={{
          label: `Type ${expected} to confirm`,
          placeholder: expected,
          pattern: d.handle ? `@?${escapeRegExp(d.handle)}` : escapeRegExp(d.email),
        }}
        onConfirm={deleteAccount}
      />
    </SettingsGroup>
  )
}
