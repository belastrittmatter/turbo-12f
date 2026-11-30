import { Info, Question } from "@phosphor-icons/react"

import { Button } from "@/components/optics/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/optics/popover"

const Kbd = ({ children }: { children: React.ReactNode }) => <kbd className="bg-muted text-foreground rounded border px-1.5 py-0.5 font-mono text-[0.7rem]">{children}</kbd>

const keys: { keys: string[]; what: string }[] = [
  { keys: ["←", "↑", "↓", "→"], what: "Move the screenshots (Shift for more)" },
  { keys: ["+", "−"], what: "Zoom in or out" },
  { keys: ["0", "1"], what: "Fit the window, or 100%" },
  { keys: ["[", "]"], what: "Previous or next screen" },
  { keys: ["C"], what: "Comment mode on or off" },
  { keys: ["Esc"], what: "Close, one layer at a time" },
]

/** The keys the viewer answers, behind a "?" so the bar stays calm. */
export function ViewerShortcuts() {
  return (
    <Popover>
      <PopoverTrigger render={<Button type="button" size="icon" variant="ghost" aria-label="Keyboard shortcuts" />}>
        <Question aria-hidden />
      </PopoverTrigger>
      <PopoverContent align="end" className="w-72 gap-2 text-sm">
        <p className="font-medium">Keyboard and mouse</p>
        <dl className="grid grid-cols-[auto_1fr] items-center gap-x-3 gap-y-1.5">
          {keys.map((k) => (
            <div key={k.what} className="contents">
              <dt className="flex gap-1">
                {k.keys.map((key) => (
                  <Kbd key={key}>{key}</Kbd>
                ))}
              </dt>
              <dd>{k.what}</dd>
            </div>
          ))}
        </dl>
        <p className="text-muted-foreground text-xs text-pretty">Drag to move. Ctrl or ⌘ with the wheel, or a pinch, zooms; the wheel and a two-finger swipe move.</p>
      </PopoverContent>
    </Popover>
  )
}

/** What the check said about a screen the plan did not name. */
export function FindingNote({ finding }: { finding: string }) {
  return (
    <Popover>
      <PopoverTrigger render={<Button type="button" size="icon-sm" variant="ghost" aria-label="What the check said" />}>
        <Info aria-hidden />
      </PopoverTrigger>
      <PopoverContent align="start" className="w-80 gap-1 text-sm">
        <p className="font-medium">What the check said</p>
        <p className="text-muted-foreground text-pretty">{finding}</p>
      </PopoverContent>
    </Popover>
  )
}
