import { Link, Outlet } from "react-router"

import { site } from "@/shared/site"

export function SiteLayout() {
  return (
    <div className="flex min-h-svh flex-col">
      <header className="border-b">
        <div className="mx-auto flex h-14 w-full max-w-5xl items-center px-4 sm:px-6">
          <Link to="/" className="focus-visible:ring-ring/40 rounded-md text-[0.95rem] font-medium tracking-tight outline-none focus-visible:ring-2">
            {site.name}
          </Link>
        </div>
      </header>
      <main className="mx-auto w-full max-w-5xl flex-1 px-4 py-10 sm:px-6 sm:py-14">
        <Outlet />
      </main>
    </div>
  )
}
