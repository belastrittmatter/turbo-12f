import { CaretDown, Check, Cpu, Lock, PlugsConnected, WarningCircle } from "@phosphor-icons/react"
import { useId, useState, type FormEvent } from "react"
import { Link } from "react-router"
import { api } from "@/api/client"
import type { Agent } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/optics/popover"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { Skeleton } from "@/components/optics/skeleton"
import { toast } from "@/components/optics/sonner"
import { Tile } from "@/components/ui-kit"
import { formatReasoning } from "@/lib/reasoning"
import type { Page } from "@/lib/use-page"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

export type { Agent } from "@/api/types"

export type AgentSelection = {
  harness: string
  model: string
  thinking: string
}

export const HARNESS_LABELS: Record<string, string> = {
  agy: "Agy",
  omp: "Omp",
}

const UPPER_WORDS = new Set(["gpt", "oss", "llm", "ai"])

export function formatModelName(model: string): string {
  const clean = model.trim()
  if (!clean) return ""
  const base = clean.includes("/") ? (clean.split("/").pop() ?? clean) : clean
  return base
    .split(/[-_]+/)
    .filter(Boolean)
    .map((part) => {
      const lower = part.toLowerCase()
      if (UPPER_WORDS.has(lower)) return lower.toUpperCase()
      return part.charAt(0).toUpperCase() + part.slice(1)
    })
    .join(" ")
}

const harnessDefault = "__default__"

const tip =
  "The agent harness, model and reasoning effort new conversations run on: the Context creator, and every project made from here on. A project keeps the agent it was made with."

export function isValidAgent(value: unknown): value is Agent {
  if (!value || typeof value !== "object") return false
  const a = value as Partial<Agent>
  return (
    typeof a.harness === "string" &&
    typeof a.model === "string" &&
    Array.isArray(a.harnesses) &&
    Boolean(a.models) &&
    typeof a.models === "object" &&
    Boolean(a.thinkingLevels) &&
    typeof a.thinkingLevels === "object"
  )
}

export function harnessLabel(harness: string): string {
  if (HARNESS_LABELS[harness]) return HARNESS_LABELS[harness]
  if (!harness) return ""
  return harness.charAt(0).toUpperCase() + harness.slice(1)
}

export function validateModelName(model: string): string | null {
  const clean = model.trim()
  if (!clean || /\s/.test(clean)) {
    return "Enter a model name with no spaces."
  }
  return null
}

export const ALL_REASONING_LEVELS = ["off", "minimal", "low", "medium", "high", "xhigh", "max"] as const

export function isHarnessConnected(agent: Pick<Agent, "availability">, harness: string): boolean {
  return agent.availability?.[harness]?.connected ?? true
}

export function harnessUnavailableReason(agent: Pick<Agent, "availability">, harness: string): string {
  return agent.availability?.[harness]?.reason || `Connect ${harnessLabel(harness)} in Connections.`
}

function reasoningItemsFor(agent: Pick<Agent, "thinkingLevels">, harness: string, includeAll = false) {
  const supported = agent.thinkingLevels[harness] ?? []
  const supportedSet = new Set(supported)
  const levels = includeAll ? [...ALL_REASONING_LEVELS] : supported
  return [
    ...(harness === "agy" ? [] : [{ value: harnessDefault, label: "Harness default", supported: true }]),
    ...levels.map((l) => ({
      value: l,
      label: formatReasoning(l),
      supported: supportedSet.has(l),
    })),
  ]
}

export function AgentTile({ operator, page }: { operator: boolean; page: Page<Agent> }) {
  if (page.data) return <AgentForm operator={operator} initial={page.data} />
  return (
    <Tile id="agent" info={tip} title="Agent" icon={<Cpu aria-hidden />}>
      {page.error ? (
        <p className="text-danger text-sm">
          The agent setting did not load: {page.error.message}{" "}
          <button type="button" onClick={page.refetch} className="underline underline-offset-4">
            Try again
          </button>
        </p>
      ) : (
        <Skeleton className={operator ? "h-14 w-full" : "h-5 w-2/3"} aria-label="Loading the agent" />
      )}
    </Tile>
  )
}

function AgentForm({ operator, initial }: { operator: boolean; initial: Agent }) {
  const [agent, setAgent] = useState(initial)
  const [harness, setHarness] = useState(initial.harness)
  const [model, setModel] = useState(initial.model)
  const [thinking, setThinking] = useState(initial.thinking)
  const [saving, setSaving] = useState(false)
  const listId = useId()

  const reasoningItems = reasoningItemsFor(agent, harness, true)
  const reasoningValue = thinking || harnessDefault
  const selectedConnected = isHarnessConnected(agent, harness)

  const changed = harness !== agent.harness || model.trim() !== agent.model || thinking !== agent.thinking || agent.error !== ""
  const save = async (e: FormEvent) => {
    e.preventDefault()
    if (!selectedConnected) return
    setSaving(true)
    try {
      const got = await api.post<AgentSelection>("/api/agent", {
        harness,
        model: model.trim(),
        thinking,
      })
      setAgent({ ...agent, ...got, set: true, error: "" })
      setHarness(got.harness)
      setModel(got.model)
      setThinking(got.thinking)
      const level = got.thinking ? ` (${formatReasoning(got.thinking)})` : ""
      toast.success(`New work runs on ${got.harness} with ${got.model}${level}.`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "The agent was not changed.")
    } finally {
      setSaving(false)
    }
  }

  return (
    <Tile id="agent" info={tip} title="Agent" icon={<Cpu aria-hidden />}>
      {agent.error && <p className="text-danger mb-3 text-sm">{agent.error}</p>}
      {operator ? (
        <form onSubmit={(e) => void save(e)} className="grid gap-3 sm:grid-cols-[11rem_minmax(0,1fr)_11rem_auto] sm:items-end">
          <div className="grid gap-1.5">
            <Label id="agent-harness-label">Harness</Label>
            <Select
              value={harness}
              onValueChange={(v) => {
                const next = String(v)
                if (!isHarnessConnected(agent, next)) return
                setHarness(next)
                setModel(agent.models[next]?.[0] ?? "")
                setThinking(next === "agy" ? "medium" : "")
              }}
              items={agent.harnesses.map((h) => ({
                value: h,
                label: isHarnessConnected(agent, h) ? harnessLabel(h) : `${harnessLabel(h)} (not connected)`,
              }))}
            >
              <SelectTrigger aria-labelledby="agent-harness-label" className="w-full font-mono">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {agent.harnesses.map((h) => {
                  const connected = isHarnessConnected(agent, h)
                  return (
                    <SelectItem key={h} value={h} disabled={!connected}>
                      {connected ? harnessLabel(h) : `${harnessLabel(h)} (not connected)`}
                    </SelectItem>
                  )
                })}
              </SelectContent>
            </Select>
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="agent-model">Model</Label>
            <Input
              id="agent-model"
              value={model}
              onChange={(e) => setModel(e.target.value)}
              list={listId}
              required
              disabled={!selectedConnected}
              className="font-mono"
              autoComplete="off"
            />
            <datalist id={listId}>
              {(agent.models[harness] ?? []).map((m) => (
                <option key={m} value={m} />
              ))}
            </datalist>
          </div>
          <div className="grid gap-1.5">
            <Label id="agent-thinking-label">Reasoning</Label>
            <Select value={reasoningValue} onValueChange={(v) => setThinking(String(v) === harnessDefault ? "" : String(v))} items={reasoningItems} disabled={!selectedConnected}>
              <SelectTrigger aria-labelledby="agent-thinking-label" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {reasoningItems.map((item) => (
                  <SelectItem key={item.value} value={item.value} disabled={!item.supported}>
                    {item.supported ? item.label : `${item.label} (unavailable)`}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <Button type="submit" disabled={saving || !changed || !model.trim() || !selectedConnected}>
            Save
          </Button>
        </form>
      ) : (
        <p className="text-sm">
          New work runs on <span className="font-mono">{agent.harness}</span> with <span className="font-mono">{agent.model}</span>
          {agent.thinking ? <> ({formatReasoning(agent.thinking)} reasoning)</> : null}.
        </p>
      )}
    </Tile>
  )
}

export function AgentPicker({
  operator,
  agent,
  value,
  onChange,
  onSaved,
  disabled = false,
  readOnly = false,
}: {
  operator: boolean
  agent: Agent | null
  value: AgentSelection | null
  onChange: (next: AgentSelection) => void
  onSaved?: (saved: AgentSelection) => void
  disabled?: boolean
  readOnly?: boolean
}) {
  const [open, setOpen] = useState(false)
  const [saving, setSaving] = useState(false)
  const [saveError, setSaveError] = useState<string | null>(null)
  const listId = useId()
  const modelInputId = useId()

  if (!isValidAgent(agent)) return null

  const current: AgentSelection = value ?? {
    harness: agent.harness,
    model: agent.model,
    thinking: agent.thinking,
  }
  const currentConnected = isHarnessConnected(agent, current.harness)
  const hasDisconnectedHarness = agent.harnesses.some((h) => !isHarnessConnected(agent, h))
  const reasoningItems = reasoningItemsFor(agent, current.harness, true)
  const reasoningValue = current.thinking || harnessDefault
  const reasoningText = current.thinking ? formatReasoning(current.thinking) : ""
  const modelText = current.model ? formatModelName(current.model) : "No model"
  const summaryParts = [harnessLabel(current.harness), modelText, reasoningText].filter(Boolean)
  const summary = summaryParts.join(" · ")
  const modelError = validateModelName(current.model)
  const modelInvalid = modelError !== null
  const changedFromDefault =
    current.harness !== agent.harness ||
    current.model.trim() !== agent.model ||
    current.thinking !== agent.thinking ||
    agent.error !== ""

  const unconnectedHarnessModels = agent.harnesses.flatMap((h) => {
    if (h === current.harness || isHarnessConnected(agent, h)) return []
    return (agent.models[h] ?? []).map((m) => ({ harness: h, model: m }))
  })

  if (!operator || readOnly) {
    return (
      <Tip label={readOnly ? summary : `${summary} (only an Operator changes the agent)`}>
        <span
          aria-label={`Agent: ${summary}`}
          className="text-muted-foreground inline-flex h-8 max-w-full min-w-0 items-center gap-1.5 rounded-lg px-2 text-xs font-medium"
        >
          {agent.error && <WarningCircle className="text-danger size-3.5 shrink-0" aria-hidden />}
          <span className="bg-muted text-foreground/80 shrink-0 rounded px-1.5 py-0.5 text-[0.6875rem] font-medium">
            {harnessLabel(current.harness)}
          </span>
          <span className="text-foreground truncate font-medium">{modelText}</span>
          {reasoningText && <span className="text-muted-foreground shrink-0">{reasoningText}</span>}
        </span>
      </Tip>
    )
  }

  const updateSelection = (next: AgentSelection) => {
    setSaveError(null)
    onChange(next)
  }

  const saveDefault = async () => {
    if (modelInvalid || saving || !currentConnected) return
    setSaving(true)
    setSaveError(null)
    try {
      const saved = await api.post<AgentSelection>("/api/agent", {
        harness: current.harness,
        model: current.model.trim(),
        thinking: current.thinking,
      })
      onChange(saved)
      onSaved?.(saved)
      const level = saved.thinking ? ` (${formatReasoning(saved.thinking)})` : ""
      toast.success(`New work runs on ${harnessLabel(saved.harness)} with ${saved.model}${level}.`)
      setOpen(false)
    } catch (err) {
      const msg = err instanceof Error ? err.message : "The agent was not changed."
      setSaveError(msg)
      toast.error(msg)
    } finally {
      setSaving(false)
    }
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <Tip label={!currentConnected ? `${summary} (${harnessUnavailableReason(agent, current.harness)})` : summary}>
        <PopoverTrigger
          render={
            <button
              type="button"
              disabled={disabled}
              aria-label={`Agent: ${summary}`}
              className={cn(
                "text-muted-foreground hover:text-foreground hover:bg-muted/70 focus-visible:ring-ring/50 inline-flex h-8 max-w-full min-w-0 items-center gap-1.5 rounded-lg px-2 text-xs font-medium outline-none transition-colors focus-visible:ring-2 disabled:opacity-50",
                (agent.error || !currentConnected) && "text-danger",
              )}
            />
          }
        >
          {(agent.error || !currentConnected) && <WarningCircle className="size-3.5 shrink-0" aria-hidden />}
          <span className="flex max-w-52 min-w-0 items-center gap-1.5 sm:max-w-80">
            <span className="bg-muted text-foreground/80 shrink-0 rounded px-1.5 py-0.5 text-[0.6875rem] font-medium">
              {harnessLabel(current.harness)}
            </span>
            <span className="text-foreground truncate font-medium">{modelText}</span>
            {reasoningText && <span className="text-muted-foreground shrink-0">{reasoningText}</span>}
            {!currentConnected && <span className="text-danger shrink-0 text-[0.6875rem]">Not connected</span>}
          </span>
          <CaretDown className="size-3 shrink-0 opacity-60" aria-hidden />
        </PopoverTrigger>
      </Tip>
      <PopoverContent align="start" className="w-80 max-w-[calc(100vw-2rem)] gap-0 overflow-hidden p-0 sm:w-96">
        <div className="flex items-start justify-between gap-2 border-b px-3.5 py-2.5">
          <div>
            <p className="text-xs font-semibold">Agent</p>
            <p className="text-muted-foreground text-[0.6875rem]">Harness, model, and reasoning effort for this conversation.</p>
          </div>
          {hasDisconnectedHarness && (
            <Link
              to="/connections"
              onClick={() => setOpen(false)}
              className="text-primary inline-flex shrink-0 items-center gap-1 rounded px-1.5 py-0.5 text-[0.6875rem] font-medium hover:underline"
            >
              <PlugsConnected className="size-3" aria-hidden />
              Connect
            </Link>
          )}
        </div>
        {(agent.error || saveError) && (
          <p role="alert" className="text-danger border-b px-3.5 py-2 text-xs">
            {saveError ?? agent.error}
          </p>
        )}
        <div className="grid gap-3 p-3.5">
          <div className="grid gap-1.5">
            <span className="text-muted-foreground text-[0.6875rem] font-medium tracking-wider uppercase">
              Harness
            </span>
            <div role="group" aria-label="Harness" className="flex flex-wrap gap-1.5">
              {agent.harnesses.map((h) => {
                const selected = current.harness === h
                const connected = isHarnessConnected(agent, h)
                const reason = !connected ? harnessUnavailableReason(agent, h) : undefined
                return (
                  <Tip key={h} label={reason}>
                    <button
                      type="button"
                      aria-disabled={!connected}
                      aria-pressed={selected}
                      onClick={() => {
                        if (!connected) return
                        updateSelection({
                          harness: h,
                          model: agent.models[h]?.[0] ?? "",
                          thinking: h === "agy" ? "medium" : "",
                        })
                      }}
                      className={cn(
                        "focus-visible:ring-ring/50 inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs font-medium transition-colors outline-none focus-visible:ring-2",
                        !connected
                          ? "bg-muted/40 text-muted-foreground/70 border-dashed opacity-65"
                          : selected
                            ? "border-foreground bg-foreground text-background"
                            : "bg-background text-muted-foreground hover:bg-muted hover:text-foreground",
                      )}
                    >
                      <span>{harnessLabel(h)}</span>
                      {!connected && (
                        <span className="text-muted-foreground inline-flex items-center gap-0.5 text-[0.625rem] font-normal">
                          <Lock className="size-2.5" aria-hidden />
                          Not connected
                        </span>
                      )}
                    </button>
                  </Tip>
                )
              })}
            </div>
          </div>

          <div className="grid gap-1.5">
            <Label htmlFor={modelInputId} className="text-muted-foreground text-[0.6875rem] font-medium tracking-wider uppercase">
              Model
            </Label>
            {((agent.models[current.harness]?.length ?? 0) > 0 || unconnectedHarnessModels.length > 0) && (
              <div role="listbox" aria-label="Models" className="bg-muted/30 grid max-h-52 gap-0.5 overflow-y-auto rounded-lg border p-1">
                {agent.models[current.harness]?.map((m) => {
                  const selected = current.model === m
                  return (
                    <Tip key={`${current.harness}:${m}`} label={!currentConnected ? harnessUnavailableReason(agent, current.harness) : undefined}>
                      <button
                        type="button"
                        role="option"
                        aria-disabled={!currentConnected}
                        aria-selected={selected}
                        onClick={() => {
                          if (!currentConnected) return
                          updateSelection({ ...current, model: m })
                        }}
                        className={cn(
                          "focus-visible:ring-ring/50 flex w-full items-center justify-between gap-2 rounded-md px-2.5 py-1.5 text-left text-xs transition-colors outline-none focus-visible:ring-2",
                          !currentConnected
                            ? "text-muted-foreground/60 opacity-65"
                            : selected
                              ? "bg-accent text-foreground font-medium"
                              : "text-muted-foreground hover:bg-muted/70 hover:text-foreground",
                        )}
                      >
                        <span className="truncate">{formatModelName(m)}</span>
                        {!currentConnected ? (
                          <span className="text-muted-foreground inline-flex shrink-0 items-center gap-1 text-[0.625rem]">
                            <Lock className="size-3" aria-hidden /> Connect
                          </span>
                        ) : (
                          selected && <Check className="size-3.5 shrink-0" aria-hidden />
                        )}
                      </button>
                    </Tip>
                  )
                })}
                {unconnectedHarnessModels.length > 0 && (
                  <>
                    <div className="text-muted-foreground mt-1 border-t px-2.5 pt-1.5 pb-0.5 text-[0.625rem] font-medium tracking-wider uppercase">
                      Unavailable (connect harness)
                    </div>
                    {unconnectedHarnessModels.map(({ harness: uh, model: um }) => (
                      <Tip key={`${uh}:${um}`} label={harnessUnavailableReason(agent, uh)}>
                        <button
                          type="button"
                          role="option"
                          aria-disabled
                          aria-selected={false}
                          className="text-muted-foreground/65 flex w-full items-center justify-between gap-2 rounded-md px-2.5 py-1.5 text-left text-xs opacity-65"
                        >
                          <span className="truncate">{formatModelName(um)}</span>
                          <span className="bg-muted text-muted-foreground inline-flex shrink-0 items-center gap-1 rounded px-1.5 py-0.5 text-[0.625rem]">
                            <Lock className="size-2.5" aria-hidden />
                            {harnessLabel(uh)}
                          </span>
                        </button>
                      </Tip>
                    ))}
                  </>
                )}
              </div>
            )}
            <Input
              id={modelInputId}
              value={current.model}
              disabled={!currentConnected}
              onChange={(e) => updateSelection({ ...current, model: e.target.value })}
              list={listId}
              placeholder={currentConnected ? "Custom model ID" : `Connect ${harnessLabel(current.harness)} first`}
              aria-invalid={modelInvalid}
              className="h-8 font-mono text-xs"
              autoComplete="off"
            />
            <datalist id={listId}>
              {(agent.models[current.harness] ?? []).map((m) => (
                <option key={m} value={m} />
              ))}
            </datalist>
            {modelError && (
              <p className="text-danger text-[0.6875rem]">{modelError}</p>
            )}
          </div>

          <div className="grid gap-1.5">
            <span className="text-muted-foreground text-[0.6875rem] font-medium tracking-wider uppercase">
              Reasoning
            </span>
            <div role="group" aria-label="Reasoning" className="flex flex-wrap gap-1.5">
              {reasoningItems.map((item) => {
                const selected = reasoningValue === item.value
                const itemAvailable = currentConnected && item.supported
                return (
                  <Tip key={item.value} label={!currentConnected ? harnessUnavailableReason(agent, current.harness) : !item.supported ? `Not supported by ${harnessLabel(current.harness)}` : undefined}>
                    <button
                      type="button"
                      aria-disabled={!itemAvailable}
                      aria-pressed={selected}
                      onClick={() => {
                        if (!itemAvailable) return
                        updateSelection({
                          ...current,
                          thinking: item.value === harnessDefault ? "" : item.value,
                        })
                      }}
                      className={cn(
                        "focus-visible:ring-ring/50 rounded-lg border px-2.5 py-1 text-xs font-medium transition-colors outline-none focus-visible:ring-2",
                        !itemAvailable
                          ? "bg-muted/40 text-muted-foreground/60 border-dashed opacity-60"
                          : selected
                            ? "border-foreground bg-foreground text-background"
                            : "bg-background text-muted-foreground hover:bg-muted hover:text-foreground",
                      )}
                    >
                      {item.label}
                    </button>
                  </Tip>
                )
              })}
            </div>
          </div>
        </div>
        <div className="bg-muted/20 flex items-center justify-between gap-2 border-t px-3.5 py-2.5">
          {changedFromDefault ? (
            <Button
              type="button"
              variant="ghost"
              size="xs"
              disabled={saving}
              onClick={() =>
                updateSelection({
                  harness: agent.harness,
                  model: agent.model,
                  thinking: agent.thinking,
                })
              }
            >
              Reset
            </Button>
          ) : (
            <span className="text-muted-foreground text-[0.6875rem]">Default for new work</span>
          )}
          <Button
            type="button"
            size="xs"
            disabled={saving || !changedFromDefault || modelInvalid || !currentConnected}
            onClick={() => void saveDefault()}
          >
            Save default
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  )
}
