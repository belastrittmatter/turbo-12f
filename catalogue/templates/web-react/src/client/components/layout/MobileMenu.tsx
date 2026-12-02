import { Search } from "lucide-react"
import { NavLink } from "react-router"

import { nav } from "@/client/components/layout/nav"
import { Button } from "@/client/components/optics/button"
import { Drawer, DrawerContent, DrawerDescription, DrawerHeader, DrawerTitle } from "@/client/components/optics/drawer"
import { cn } from "@/client/lib/utils"
import { site } from "@/shared/site"

export function MobileMenu({
  open,
  onOpenChange,
  onSearch,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  onSearch: () => void
}) {
  return (
    <Drawer open={open} onOpenChange={onOpenChange}>
      <DrawerContent>
        <DrawerHeader className="group-data-[vaul-drawer-direction=bottom]/drawer-content:text-left">
          <DrawerTitle className="text-3xl font-semibold tracking-tight">Menu</DrawerTitle>
          <DrawerDescription className="text-sm">{site.description}</DrawerDescription>
        </DrawerHeader>
        <nav aria-label="Mobile" className="flex flex-col px-1">
          {nav.map((item) => (
            <NavLink
              key={item.to}
              to={item.to}
              end
              onClick={() => onOpenChange(false)}
              className={({ isActive }) =>
                cn(
                  "hover:bg-muted flex items-center justify-between rounded-lg px-3 py-3 text-base transition-colors",
                  isActive ? "text-foreground" : "text-muted-foreground"
                )
              }
            >
              {item.label}
              <span className="text-muted-foreground font-mono text-xs">{item.to}</span>
            </NavLink>
          ))}
        </nav>
        <div className="px-4 pt-3 pb-6">
          <Button
            variant="secondary"
            size="lg"
            className="h-10 w-full text-sm"
            onClick={() => {
              onOpenChange(false)
              onSearch()
            }}
          >
            <Search />
            Search pages
          </Button>
        </div>
      </DrawerContent>
    </Drawer>
  )
}
