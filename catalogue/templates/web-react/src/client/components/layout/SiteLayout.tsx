import { lazy, Suspense, useState } from "react"
import { useHotkeys } from "react-hotkeys-hook"
import { Menu, Search } from "lucide-react"
import { Link, NavLink, Outlet } from "react-router"

import { nav } from "@/client/components/layout/nav"
import { Button } from "@/client/components/optics/button"
import { Kbd } from "@/client/components/optics/kbd"
import { cn } from "@/client/lib/utils"
import { site } from "@/shared/site"

const CommandMenu = lazy(() => import("@/client/components/layout/CommandMenu").then((m) => ({ default: m.CommandMenu })))
const MobileMenu = lazy(() => import("@/client/components/layout/MobileMenu").then((m) => ({ default: m.MobileMenu })))

function useLazyDialog() {
  const [open, setOpen] = useState(false)
  const [mounted, setMounted] = useState(false)
  const change = (next: boolean) => {
    if (next) setMounted(true)
    setOpen(next)
  }
  return { open, mounted, change }
}

export function SiteLayout() {
  const command = useLazyDialog()
  const menu = useLazyDialog()

  useHotkeys("mod+k", () => command.change(!command.open), { enableOnFormTags: true, preventDefault: true })

  return (
    <div className="flex min-h-svh flex-col">
      <header className="bg-background/80 supports-[backdrop-filter]:bg-background/70 sticky top-0 z-40 border-b backdrop-blur-md">
        <div className="mx-auto flex h-14 w-full max-w-5xl items-center justify-between gap-4 px-4 sm:border-x sm:px-6">
          <Link to="/" className="focus-visible:ring-ring/40 flex items-center gap-2.5 rounded-md outline-none focus-visible:ring-2">
            <span className="bg-foreground text-background grid size-7 place-items-center rounded-md font-serif text-lg leading-none italic">
              {site.name.charAt(0)}
            </span>
            <span className="text-[0.95rem] font-medium tracking-tight">{site.name}</span>
          </Link>
          <div className="flex items-center gap-1">
            <nav aria-label="Main" className="hidden items-center gap-1 text-sm sm:flex">
              {nav.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end
                  className={({ isActive }) =>
                    cn("hover:text-foreground rounded-md px-3 py-1.5 transition-colors", isActive ? "text-foreground" : "text-muted-foreground")
                  }
                >
                  {item.label}
                </NavLink>
              ))}
            </nav>
            <Button
              variant="outline"
              className="text-muted-foreground ml-2 hidden h-8 w-44 justify-between pr-1 pl-2.5 sm:inline-flex"
              onClick={() => command.change(true)}
            >
              <span className="flex items-center gap-2">
                <Search />
                Search
              </span>
              <Kbd variant="legacy" className="font-mono">
                ⌘K
              </Kbd>
            </Button>
            <Button variant="ghost" size="icon-lg" className="sm:hidden" aria-label="Search pages" onClick={() => command.change(true)}>
              <Search />
            </Button>
            <Button variant="ghost" size="icon-lg" className="sm:hidden" aria-label="Open menu" onClick={() => menu.change(true)}>
              <Menu />
            </Button>
          </div>
        </div>
      </header>
      <main className="mx-auto w-full max-w-5xl flex-1 sm:border-x">
        <Outlet />
      </main>
      <footer className="border-t">
        <div className="text-muted-foreground mx-auto flex w-full max-w-5xl flex-col gap-1 px-4 py-6 text-sm sm:flex-row sm:items-center sm:justify-between sm:border-x sm:px-6">
          <span>
            <span className="font-mono text-xs">© {new Date().getFullYear()}</span> {site.name}
          </span>
          <span className="text-pretty">{site.description}</span>
        </div>
      </footer>
      <Suspense fallback={null}>
        {command.mounted && <CommandMenu open={command.open} onOpenChange={command.change} />}
        {menu.mounted && <MobileMenu open={menu.open} onOpenChange={menu.change} onSearch={() => command.change(true)} />}
      </Suspense>
    </div>
  )
}
