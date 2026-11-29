import { CaretDown, Check, Lightning, MagicWand, Shield, ShieldCheck, Warning, WarningOctagon, type Icon } from "@phosphor-icons/react"
import { useState } from "react"

import { setMode, useMode } from "@/api/observer"
import type { ModeId, ModePage } from "@/api/types"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/optics/dropdown-menu"
import { toast } from "@/components/optics/sonner"
import { toneClasses, type Tone } from "@/components/status"
import { formatAgoAt } from "@/lib/format"
import { cn } from "@/lib/utils"

type ModeTone = Extract<Tone, "neutral" | "info" | "warn">

const modeLook: Record<ModeId, { icon: Icon; tone: ModeTone }> = {
  review: { icon: ShieldCheck, tone: "info" },
  default: { icon: Shield, tone: "neutral" },
  auto: { icon: MagicWand, tone: "neutral" },
  turbo: { icon: Lightning, tone: "warn" },
}

const triggerTone: Record<ModeTone | "danger", string> = {
  neutral: "bg-background text-foreground hover:bg-accent",
  info: cn(toneClasses.info.chip, toneClasses.info.card, "hover:bg-info/15"),
  warn: cn(toneClasses.warn.chip, toneClasses.warn.card, "hover:bg-warning/20"),
  danger: cn(toneClasses.danger.chip, toneClasses.danger.card, "hover:bg-danger/15"),
}

const compactTone: Record<ModeTone | "danger", string> = {
  neutral: "text-muted-foreground hover:text-foreground hover:bg-muted/70 border-transparent",
  info: "text-info hover:bg-info/10 border-transparent",
  warn: "text-warning hover:bg-warning/10 border-transparent",
  danger: "text-danger hover:bg-danger/10 border-transparent",
}

const turboWarning = "Commands run without anyone checking them. Only the data-loss stop remains."

function ModeRow({ id, label, description, current }: { id: ModeId; label: string; description: string; current?: boolean }) {
  const look = modeLook[id]
  return (
    <>
      <look.icon className={cn("mt-0.5 size-4! self-start", look.tone === "neutral" ? "text-muted-foreground" : toneClasses[look.tone].text)} weight={look.tone === "neutral" ? "regular" : "fill"} aria-hidden />
      <span className="grid min-w-0 flex-1 gap-0.5">
        <span className="text-foreground text-sm font-medium">{label}</span>
        <span className="text-muted-foreground text-xs text-pretty">{description}</span>
      </span>
      {current && <Check className="text-foreground mt-0.5 size-3.5 self-start" weight="bold" aria-label="Current mode" />}
    </>
  )
}

export function ModeMenu({ page, compact = false, disabled = false }: { page: ModePage; compact?: boolean; disabled?: boolean }) {
  const [saving, setSaving] = useState(false)
  const current = page.modes.find((m) => m.id === page.mode)
  const label = current?.label ?? page.mode
  const look = modeLook[page.mode]
  const unread = page.error !== ""
  const TriggerIcon = unread ? WarningOctagon : look.icon
  const tone = unread ? "danger" : look.tone

  const change = async (next: ModeId) => {
    if (next === page.mode && !unread) return
    const nextLabel = page.modes.find((m) => m.id === next)?.label ?? next
    setSaving(true)
    try {
      await setMode(next)
      toast.success(`Conversation permission set to ${nextLabel}.`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "The permission was not changed.")
    } finally {
      setSaving(false)
    }
  }

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <button
            type="button"
            disabled={disabled}
            aria-label={unread ? `Conversation permission: ${label}. The permission setting could not be read.` : `Conversation permission: ${label}`}
            className={cn(
              "focus-visible:ring-ring/50 inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg border outline-none transition-colors focus-visible:ring-2",
              compact ? cn("px-2 text-xs font-medium", compactTone[tone]) : cn("px-2 text-sm font-medium sm:px-2.5", triggerTone[tone]),
              "disabled:pointer-events-none disabled:opacity-50",
            )}
          />
        }
      >
        <TriggerIcon className="size-4" weight={tone === "neutral" ? "regular" : "fill"} aria-hidden />
        <span className={compact ? "truncate max-w-28" : "hidden sm:inline"}>{label}</span>
        <CaretDown className="size-3 opacity-60" aria-hidden />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-80 p-1.5">
        <div className="px-2 pt-1.5 pb-2">
          <p className="text-foreground text-sm font-semibold">Conversation permission</p>
          <p className="text-muted-foreground mt-0.5 text-xs text-pretty">Controls when commands ask for approval during builds.</p>
        </div>
        <DropdownMenuSeparator className="mx-0 mt-0 mb-1" />
        {unread && (
          <p className={cn("mx-1 mb-1 flex items-start gap-2 rounded-md px-2 py-1.5 text-xs break-words", toneClasses.danger.chip)}>
            <WarningOctagon className="mt-0.5 size-3.5 shrink-0" weight="fill" aria-hidden />
            <span className="min-w-0">{page.error}</span>
          </p>
        )}
        {page.canChange ? (
          <DropdownMenuRadioGroup value={unread ? null : page.mode} onValueChange={(v) => void change(v as ModeId)}>
            {page.modes.map((m) => (
              <DropdownMenuRadioItem
                key={m.id}
                value={m.id}
                disabled={saving}
                className={cn("data-[checked]:bg-accent/60 items-start gap-2.5 py-2 pr-8", m.id === "turbo" && "focus:bg-warning/10")}
              >
                <ModeRow id={m.id} label={m.label} description={m.description} />
              </DropdownMenuRadioItem>
            ))}
          </DropdownMenuRadioGroup>
        ) : (
          <ul className="grid">
            {page.modes.map((m) => (
              <li key={m.id} className={cn("flex items-start gap-2.5 rounded-md px-2 py-2", unread ? undefined : m.id === page.mode ? "bg-accent/60" : "opacity-60")}>
                <ModeRow id={m.id} label={m.label} description={m.description} current={!unread && m.id === page.mode} />
              </li>
            ))}
          </ul>
        )}
        {page.mode === "turbo" && (
          <p className={cn("mx-1 mt-1 flex items-start gap-2 rounded-md px-2 py-1.5 text-xs", toneClasses.warn.chip)}>
            <Warning className="mt-0.5 size-3.5 shrink-0" weight="fill" aria-hidden />
            {turboWarning}
          </p>
        )}
        <DropdownMenuSeparator />
        <p className="text-muted-foreground px-2 py-1.5 text-xs">
          {page.canChange ? null : "Only an Operator can change permissions. "}
          {page.by ? `Set by ${page.by} ${formatAgoAt(page.at)}.` : unread ? null : "Default asks before sensitive operations."}
        </p>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

export function ModeSwitch({ compact = false, disabled = false }: { compact?: boolean; disabled?: boolean }) {
  const { data } = useMode()
  return data && Array.isArray(data.modes) ? <ModeMenu page={data} compact={compact} disabled={disabled} /> : null
}
