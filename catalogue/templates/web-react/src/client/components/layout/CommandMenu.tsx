import { ArrowUpRight } from "lucide-react"
import { useNavigate } from "react-router"

import { nav } from "@/client/components/layout/nav"
import {
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/client/components/optics/command"

export function CommandMenu({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const navigate = useNavigate()
  return (
    <CommandDialog open={open} onOpenChange={onOpenChange} title="Go to a page" description="Type a page name, then press Enter.">
      <CommandInput placeholder="Where to?" />
      <CommandList>
        <CommandEmpty>No page matches.</CommandEmpty>
        <CommandGroup heading="Pages">
          {nav.map((item) => (
            <CommandItem
              key={item.to}
              value={item.label}
              onSelect={() => {
                onOpenChange(false)
                void navigate(item.to)
              }}
            >
              <ArrowUpRight />
              <span>{item.label}</span>
              <span className="text-muted-foreground ml-auto font-mono text-xs">{item.to}</span>
            </CommandItem>
          ))}
        </CommandGroup>
      </CommandList>
    </CommandDialog>
  )
}
