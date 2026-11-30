import { CaretDown, CaretLeft, CaretRight } from "@phosphor-icons/react"

import { Button } from "@/components/optics/button"
import { DropdownMenu, DropdownMenuContent, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger } from "@/components/optics/dropdown-menu"

/** The mock's screens as one control: previous, the name of this one (a menu of all of them), next. */
export function ScreenSwitcher({
  screens,
  activeId,
  onChoose,
}: {
  screens: { id: string; name: string }[]
  activeId: string
  onChoose: (id: string) => void
}) {
  const at = Math.max(
    0,
    screens.findIndex((s) => s.id === activeId),
  )
  const active = screens[at]!
  return (
    <div className="flex items-center rounded-lg border" role="group" aria-label="Screen">
      <Button type="button" size="icon" variant="ghost" className="size-7" aria-label="Previous screen" disabled={at === 0} onClick={() => onChoose(screens[at - 1]!.id)}>
        <CaretLeft aria-hidden />
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger render={<Button type="button" size="sm" variant="ghost" aria-label={`Screen: ${active.name}`} className="max-w-48 justify-between gap-2" />}>
          <span className="truncate">{active.name}</span>
          <span className="text-muted-foreground shrink-0 text-xs tabular-nums">
            {at + 1}/{screens.length}
          </span>
          <CaretDown aria-hidden className="size-3 shrink-0 opacity-60" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-56">
          <DropdownMenuRadioGroup value={active.id} onValueChange={onChoose}>
            {screens.map((s) => (
              <DropdownMenuRadioItem key={s.id} value={s.id} className="min-h-8 text-sm">
                {s.name}
              </DropdownMenuRadioItem>
            ))}
          </DropdownMenuRadioGroup>
        </DropdownMenuContent>
      </DropdownMenu>
      <Button
        type="button"
        size="icon"
        variant="ghost"
        className="size-7"
        aria-label="Next screen"
        disabled={at === screens.length - 1}
        onClick={() => onChoose(screens[at + 1]!.id)}
      >
        <CaretRight aria-hidden />
      </Button>
    </div>
  )
}
