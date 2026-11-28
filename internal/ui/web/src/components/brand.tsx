import { Link } from "react-router"

import { cn } from "@/lib/utils"

export function BrandMark({ className = "size-6" }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" className={className} role="img" aria-label="turbo-12f" fill="none">
      <rect width="24" height="24" rx="6" className="fill-primary" />
      <text x="12" y="16.2" textAnchor="middle" fontSize="11" fontWeight="700" className="fill-primary-foreground font-mono">
        12
      </text>
    </svg>
  )
}

export function Wordmark({ className }: { className?: string }) {
  return <span className={cn("font-mono text-[0.95rem] font-semibold tracking-tight", className)}>turbo-12f</span>
}

export function Brand({ compact = false }: { compact?: boolean }) {
  return (
    <Link to="/" aria-label="turbo-12f home" title={compact ? "turbo-12f home" : undefined} className="focus-visible:ring-ring/50 flex items-center gap-2.5 rounded-lg outline-none focus-visible:ring-2">
      <BrandMark />
      {!compact && <Wordmark />}
    </Link>
  )
}
