import { PencilSimple } from "@phosphor-icons/react"
import { useState } from "react"

import type { ProfileResponse, UserProfile } from "@/api/types"
import { ProfileForm, askStyles, risks, standards } from "@/components/observer-profile/profile-form"
import { Button } from "@/components/optics/button"
import { ErrorState, PageSkeleton } from "@/components/page"
import { Tile } from "@/components/ui-kit"
import { usePage } from "@/lib/use-page"

type Row = { label: string; value: string; hint?: string }

export function profileRows(p: UserProfile): Row[] {
  const rows: Row[] = []
  if (p.tradeoffPriority) rows.push({ label: "When there is a trade-off", value: p.tradeoffPriority })
  const risk = risks.find((r) => r.value === p.riskTolerance)
  if (risk) rows.push({ label: "Risk", value: risk.label, hint: risk.hint })
  const ask = askStyles.find((a) => a.value === p.askStyle)
  if (ask) rows.push({ label: "Being asked", value: ask.label, hint: ask.hint })
  for (const s of standards) {
    const text = p[s.key]
    if (typeof text === "string" && text.trim() !== "") rows.push({ label: s.label, value: text })
  }
  return rows
}

function leave() {
  requestAnimationFrame(() => document.getElementById("observer-profile-title")?.scrollIntoView({ block: "nearest" }))
}

export function YourProfile() {
  const page = usePage<ProfileResponse>("/api/account/profile", 60000, { initial: null })
  const [editing, setEditing] = useState(false)
  const data = page.data
  const rows = data ? profileRows(data.profile) : []

  return (
    <Tile
      id="observer-profile"
      title="Your profile"
      className={editing ? "@4xl/main:col-span-2" : undefined}
      action={
        data &&
        !editing &&
        rows.length > 0 && (
          <Button type="button" variant="outline" size="sm" onClick={() => setEditing(true)}>
            <PencilSimple aria-hidden /> Edit
          </Button>
        )
      }
    >
      {!data ? (
        page.error ? (
          <ErrorState error={page.error} onRetry={page.refetch} />
        ) : (
          <PageSkeleton rows={2} />
        )
      ) : editing ? (
        <ProfileForm
          mode="settings"
          onCancel={() => {
            setEditing(false)
            leave()
          }}
          onSaved={() => {
            setEditing(false)
            page.refetch()
            leave()
          }}
        />
      ) : (
        <>
          {data.warning && (
            <p role="status" className="text-warning text-sm">
              {data.warning}
            </p>
          )}
          {rows.length === 0 ? (
            <div className="grid justify-items-start gap-3">
              <p className="text-muted-foreground text-sm text-pretty">It uses its own judgement until you tell it how you decide.</p>
              <Button type="button" onClick={() => setEditing(true)}>
                Tell it how you decide
              </Button>
            </div>
          ) : (
            <>
              <dl className="divide-y">
                {rows.map((r) => (
                  <div key={r.label} className="grid gap-0.5 py-3 first:pt-0">
                    <dt className="text-muted-foreground text-xs">{r.label}</dt>
                    <dd className="text-sm text-pretty break-words whitespace-pre-wrap">
                      {r.value}
                      {r.hint && <span className="text-muted-foreground block text-xs">{r.hint}</span>}
                    </dd>
                  </div>
                ))}
              </dl>
              <p className="text-muted-foreground text-xs">Sent to the Observer with every decision it makes for you.</p>
            </>
          )}
        </>
      )}
    </Tile>
  )
}
