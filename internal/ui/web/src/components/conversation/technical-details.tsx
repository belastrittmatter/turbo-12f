import { CaretRight, Check, Copy } from "@phosphor-icons/react"
import { useEffect, useState } from "react"

import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/optics/collapsible"
import { Tip } from "@/components/optics/tooltip"
import { findingHeadline, stepName, technicalText, type FindingGroup } from "@/components/conversation/blocker"
import { cn } from "@/lib/utils"

function Viewports({ list }: { list: string[] }) {
  if (list.length === 0) return null
  return (
    <ul aria-label="Viewports" className="flex flex-wrap gap-1">
      {list.map((v) => (
        <li key={v}>
          <Badge variant="outline" className="font-mono">
            {v}
          </Badge>
        </li>
      ))}
    </ul>
  )
}

/** The short rows of the Blockers tile: what is wrong in a few words, where, and on which viewports. */
export function FindingGroupList({ groups }: { groups: FindingGroup[] }) {
  return (
    <ul className="divide-y">
      {groups.map((g) => (
        <li key={g.key} className="grid gap-1.5 py-2.5 first:pt-0 last:pb-0">
          <p className="line-clamp-2 text-sm text-pretty break-words">{findingHeadline(g)}</p>
          <div className="text-muted-foreground flex flex-wrap items-center gap-x-2 gap-y-1 text-xs">
            <span>{g.laneTitle || g.lane}</span>
            {g.step && <span>{stepName(g)}</span>}
            {g.rule && <span className="font-mono">{g.rule}</span>}
          </div>
          <Viewports list={g.viewports} />
        </li>
      ))}
    </ul>
  )
}

function CopyDetails({ text }: { text: string }) {
  const [copied, setCopied] = useState(false)
  useEffect(() => {
    if (!copied) return
    const t = setTimeout(() => setCopied(false), 2000)
    return () => clearTimeout(t)
  }, [copied])
  return (
    <Tip label="Copy for a developer">
      <Button
        variant="ghost"
        size="sm"
        onClick={() => {
          void navigator.clipboard?.writeText(text).then(() => setCopied(true))
        }}
      >
        {copied ? <Check aria-hidden /> : <Copy aria-hidden />}
        {copied ? "Copied" : "Copy"}
      </Button>
    </Tip>
  )
}

export function TechnicalDetails({ title, lane, groups, reason, className }: { title: string; lane: string; groups: FindingGroup[]; reason: string; className?: string }) {
  const [open, setOpen] = useState(false)
  if (groups.length === 0 && reason.trim() === "") return null
  const count = groups.length
  return (
    <Collapsible open={open} onOpenChange={setOpen} className={className}>
      <div className="flex items-center justify-between gap-2">
        <CollapsibleTrigger className="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 -ml-1 inline-flex items-center gap-1 rounded-md px-1 py-0.5 text-xs font-medium outline-none focus-visible:ring-2">
          <CaretRight className={cn("size-3.5 transition-transform", open && "rotate-90")} aria-hidden />
          Technical details
          {count > 0 && <span className="tabular-nums">· {count}</span>}
        </CollapsibleTrigger>
        {open && <CopyDetails text={technicalText(title, lane, groups, reason)} />}
      </div>
      <CollapsibleContent>
        <div className="grid gap-2 pt-2">
          {reason.trim() !== "" && (
            <div className="grid gap-1">
              <p className="text-muted-foreground text-xs">What the factory recorded</p>
              <pre className="bg-muted/40 rounded-lg border p-2.5 font-mono text-xs break-words whitespace-pre-wrap">{reason.trim()}</pre>
            </div>
          )}
          {groups.length > 0 && (
            <ul aria-label="Findings" className="grid gap-2">
              {groups.map((g) => (
                <li key={g.key} className="bg-muted/25 grid min-w-0 gap-1.5 rounded-lg border p-2.5 text-xs">
                  <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                    {g.screen && <span className="font-medium">{g.screen}</span>}
                    {g.after && <span className="text-muted-foreground">after “{g.after}”</span>}
                    {g.step && <span className="text-muted-foreground">{stepName(g)}</span>}
                    {g.rule && <span className="text-muted-foreground font-mono">{g.rule}</span>}
                    {g.path && (
                      <span className="text-muted-foreground font-mono">
                        {g.path}
                        {g.line > 0 && `:${g.line}`}
                      </span>
                    )}
                  </div>
                  <Viewports list={g.viewports} />
                  <p className="font-mono break-words whitespace-pre-wrap">{g.message}</p>
                </li>
              ))}
            </ul>
          )}
        </div>
      </CollapsibleContent>
    </Collapsible>
  )
}
