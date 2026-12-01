import { Hourglass, UserCheck } from "@phosphor-icons/react"
import { useState } from "react"

import type { TeamPage, TeamRequest, TeamRole } from "@/api/types"
import { agoInWords, PersonRow } from "@/components/account/team/person-row"
import { Confirm } from "@/components/confirm"
import { Rows, Section } from "@/components/evidence/frame"
import { Button } from "@/components/optics/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { teamRoleOptions } from "@/components/team-setup-panel"
import { formatTime } from "@/lib/format"
import type { RunAction } from "@/lib/use-actions"
import { Tip } from "@/components/optics/tooltip"

function RequestRow({ slug, teamName, r, busy, run }: { slug: string; teamName: string; r: TeamRequest; busy: boolean; run: RunAction }) {
  const [role, setRole] = useState<TeamRole>("viewer")
  const base = `/api/t/${encodeURIComponent(slug)}/requests`
  const who = r.name || r.email
  return (
    <PersonRow
      edge
      avatar={
        <span aria-hidden className="text-muted-foreground grid size-8 shrink-0 place-items-center rounded-full border border-dashed">
          <Hourglass className="size-4" />
        </span>
      }
      trailing={
        <>
          <Select<TeamRole> value={role} onValueChange={(v) => v && setRole(v)} items={teamRoleOptions} disabled={busy}>
            <SelectTrigger aria-label={`Role for ${who}`} className="h-8 w-28 text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {teamRoleOptions.map((o) => (
                <SelectItem key={o.value} value={o.value}>
                  <span className="grid">
                    <span>{o.label}</span>
                    <span className="text-muted-foreground text-xs">{o.hint}</span>
                  </span>
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Button size="sm" disabled={busy} onClick={() => void run(`${base}/approve`, { email: r.email, code: r.code, role }, `${who} is on ${teamName}.`)}>
            <UserCheck aria-hidden /> Approve
          </Button>
          <Confirm
            trigger={
              <Button variant="outline" size="sm" disabled={busy}>
                Deny
              </Button>
            }
            title={`Deny ${who}?`}
            description="Their request is removed. They can ask again."
            confirmLabel="Deny"
            destructive
            onConfirm={() => run(`${base}/deny`, { email: r.email }, `${who} is not let in.`)}
          />
        </>
      }
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <span className="truncate text-sm font-medium">{who}</span>
        <span className="text-muted-foreground inline-flex items-center gap-1.5 text-xs">
          Code <span className="text-foreground font-mono text-sm font-semibold tracking-[0.2em]">{r.code}</span>
        </span>
      </div>
      <Tip label={formatTime(r.created)}>
        <div className="text-muted-foreground truncate text-xs">
          {r.name && `${r.email} · `}
          {agoInWords(r.created)}
        </div>
      </Tip>
    </PersonRow>
  )
}

/** People who opened this team and asked to join. They need an admin now, so they carry the kerb and Approve is the first action. */
export function TeamRequests({ d, busy, run }: { d: TeamPage; busy: boolean; run: RunAction }) {
  const requests = d.requests ?? []
  if (!d.canManage || requests.length === 0) return null
  return (
    <Section title="Asking to join" count={requests.length}>
      <Rows label="People asking to join">
        {requests.map((r) => (
          <RequestRow key={r.email} slug={d.slug} teamName={d.name} r={r} busy={busy} run={run} />
        ))}
      </Rows>
    </Section>
  )
}
