import { ArrowSquareOut, Plus } from "@phosphor-icons/react"

import type { IntegrationVar, ProjectEnvironment, ProjectIntegration } from "@/api/types"
import { Button } from "@/components/optics/button"
import { StatusDot } from "@/components/status"
import { CopyButton } from "@/components/ui-kit"

const authLabel: Record<ProjectIntegration["auth"], string> = {
  oauth_app: "Sign-in app",
  api_key: "API key",
  webhook_secret: "Webhook",
}

const envLabel: Record<ProjectEnvironment, string> = { development: "Development", preview: "Preview", production: "Production" }

const sites = ["Test site", "Live site"]

function VarRow({ v, canEdit, onAddKey }: { v: IntegrationVar; canEdit: boolean; onAddKey: (name: string) => void }) {
  const missing = v.missing.length > 0
  const where = (missing ? v.missing : v.set).map((e) => envLabel[e] ?? e).join(", ")
  return (
    <li className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
      <span className="font-mono text-[0.8125rem] break-all">{v.name}</span>
      <span className="flex items-center gap-2">
        <span className={missing ? "text-warning text-xs font-medium" : "text-muted-foreground text-xs"}>{missing ? `Missing in ${where}` : `Set in ${where}`}</span>
        {missing && canEdit && (
          <Button type="button" size="sm" variant="outline" onClick={() => onAddKey(v.name)} aria-label={`Add ${v.name}`}>
            <Plus aria-hidden /> Add key
          </Button>
        )}
      </span>
    </li>
  )
}

function Addresses({ integration }: { integration: ProjectIntegration }) {
  if (!integration.path) return null
  const kind = integration.auth === "webhook_secret" ? "Webhook address" : "Callback address"
  return (
    <div className="grid gap-1.5">
      <p className="text-muted-foreground text-xs">
        {kind} to register with {integration.name}
      </p>
      {integration.callbacks.length === 0 ? (
        <p className="text-muted-foreground text-xs">Shown once the test site or the live site is online.</p>
      ) : (
        <ul className="grid gap-1">
          {sites.map((label) => {
            const found = integration.callbacks.find((c) => c.label === label)
            return (
              <li key={label} className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                <span className="text-muted-foreground w-20 shrink-0 text-xs">{label}</span>
                {found ? (
                  <span className="inline-flex min-w-0 items-center gap-0.5">
                    <code className="font-mono text-xs break-all">{found.url}</code>
                    <CopyButton text={found.url} label={`Copy the ${label.toLowerCase()} address`} />
                  </span>
                ) : (
                  <span className="text-muted-foreground text-xs">Shown once it is online</span>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}

export function IntegrationsSection({ integrations, canEdit, onAddKey }: { integrations: ProjectIntegration[]; canEdit: boolean; onAddKey: (name: string) => void }) {
  if (integrations.length === 0) return null
  return (
    <section aria-labelledby="integrations" className="mb-8 w-full space-y-2">
      <h2 id="integrations" className="text-sm font-medium">
        Integrations
      </h2>
      <ul className="bg-card divide-y overflow-hidden rounded-xl border shadow-xs">
        {integrations.map((it) => (
          <li key={it.provider} className="grid gap-3 p-4">
            <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-1">
              <div className="min-w-0">
                <p className="font-medium">
                  {it.name} <span className="text-muted-foreground text-xs font-normal">{authLabel[it.auth]}</span>
                </p>
                <p className="text-muted-foreground text-sm text-pretty">{it.use}</p>
              </div>
              <span className="inline-flex shrink-0 items-center gap-1.5 text-xs font-medium">
                <StatusDot tone={it.ready ? "success" : "warn"} />
                <span className={it.ready ? undefined : "text-warning"}>{it.ready ? "Ready" : "Missing key"}</span>
              </span>
            </div>
            <ul className="grid gap-1.5">
              {it.vars.map((v) => (
                <VarRow key={v.name} v={v} canEdit={canEdit} onAddKey={onAddKey} />
              ))}
            </ul>
            <Addresses integration={it} />
            <p className="text-muted-foreground text-xs text-pretty">
              {it.keysHint}{" "}
              {it.keysUrl && (
                <a href={it.keysUrl} target="_blank" rel="noreferrer" className="text-foreground inline-flex items-center gap-1 underline underline-offset-4">
                  Get the keys <ArrowSquareOut aria-hidden className="size-3.5" />
                </a>
              )}
            </p>
          </li>
        ))}
      </ul>
    </section>
  )
}
