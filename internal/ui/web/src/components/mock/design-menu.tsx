import { CaretDown, Palette } from "@phosphor-icons/react"

import { Button } from "@/components/optics/button"
import { DropdownMenu, DropdownMenuContent, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger } from "@/components/optics/dropdown-menu"
import { designSwatch, mockDesigns, type ChosenDesign } from "@/components/mock/designs"

/** A design in miniature: its page colour, a line of text and its accent. */
function Swatch({ id, palette }: { id: ChosenDesign; palette: string[] | undefined }) {
  const { bg, fg, accent } = designSwatch(id, palette)
  return (
    <span aria-hidden className="relative block h-5 w-8 shrink-0 overflow-hidden rounded border" style={{ background: bg }}>
      <span className="absolute top-1 left-1 h-0.5 w-4 rounded-full" style={{ background: fg }} />
      <span className="absolute top-2.5 left-1 h-0.5 w-2.5 rounded-full opacity-50" style={{ background: fg }} />
      <span className="absolute right-1 bottom-1 size-1.5 rounded-full" style={{ background: accent }} />
    </span>
  )
}

/** One control for the design of the mock: the menu lists them with a preview of each. */
export function DesignMenu({
  active,
  suggested,
  palette,
  onChoose,
}: {
  active: ChosenDesign
  suggested: ChosenDesign
  palette: string[] | undefined
  onChoose: (id: ChosenDesign) => void
}) {
  const current = mockDesigns.find((d) => d.id === active)!
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<Button type="button" size="sm" variant="ghost" aria-label={`Design: ${current.label}`} />}>
        <Palette aria-hidden /> {current.label} <CaretDown aria-hidden className="size-3 opacity-60" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-60">
        <DropdownMenuRadioGroup value={active} onValueChange={(v) => onChoose(v as ChosenDesign)}>
          {mockDesigns.map((d) => (
            <DropdownMenuRadioItem key={d.id} value={d.id} className="min-h-9 text-sm">
              <Swatch id={d.id} palette={palette} />
              <span className="min-w-0">
                <span className="block">{d.label}</span>
                <span className="text-muted-foreground block text-xs">{d.id === suggested ? "Suggested for this project" : d.hint}</span>
              </span>
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
