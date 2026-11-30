import { Question } from "@phosphor-icons/react"

import { Button } from "@/components/optics/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/optics/popover"

const Kbd = ({ children }: { children: React.ReactNode }) => (
  <kbd className="bg-muted text-foreground rounded border px-1.5 py-0.5 font-mono text-[0.7rem]">{children}</kbd>
)

/** The keys the viewer answers, behind a "?" so the bar stays calm. */
export function Shortcuts() {
  return (
    <Popover>
      <PopoverTrigger render={<Button type="button" size="icon" variant="ghost" aria-label="Keyboard shortcuts" />}>
        <Question aria-hidden />
      </PopoverTrigger>
      <PopoverContent align="end" className="w-60 gap-2 text-sm">
        <p className="font-medium">Keyboard</p>
        <dl className="grid grid-cols-[auto_1fr] items-center gap-x-3 gap-y-1.5">
          <dt className="flex gap-1">
            <Kbd>←</Kbd>
            <Kbd>→</Kbd>
          </dt>
          <dd>Previous or next screen</dd>
          <dt>
            <Kbd>C</Kbd>
          </dt>
          <dd>Comment mode on or off</dd>
          <dt>
            <Kbd>Esc</Kbd>
          </dt>
          <dd>Close, one layer at a time</dd>
          <dt>
            <Kbd>Tab</Kbd>
          </dt>
          <dd>Stays inside the viewer</dd>
        </dl>
      </PopoverContent>
    </Popover>
  )
}
