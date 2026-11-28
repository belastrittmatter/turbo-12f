import { Link, useLocation, useSearchParams } from "react-router"

import { cn } from "@/lib/utils"

export function useDetailed(): boolean {
  const [params] = useSearchParams()
  return params.get("view") === "detailed"
}

export function ViewSwitch({ className }: { className?: string }) {
  const { pathname, search } = useLocation()
  const detailed = useDetailed()
  const params = new URLSearchParams(search)
  params.delete("view")
  const plain = params.toString()
  params.set("view", "detailed")
  const items = [
    { label: "Simple", to: plain ? `${pathname}?${plain}` : pathname, on: !detailed },
    { label: "Detailed", to: `${pathname}?${params.toString()}`, on: detailed },
  ]
  return (
    <nav aria-label="Level of detail" className={className}>
      <div className="bg-muted/60 inline-flex rounded-lg border p-0.5">
        {items.map((item) => (
          <Link
            key={item.label}
            to={item.to}
            replace
            aria-current={item.on ? "true" : undefined}
            className={cn(
              "text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 rounded-md px-3 py-1 text-xs font-medium outline-none transition-colors focus-visible:ring-2",
              item.on && "bg-background text-foreground shadow-sm ring-1 ring-black/5 dark:ring-white/10",
            )}
          >
            {item.label}
          </Link>
        ))}
      </div>
    </nav>
  )
}
