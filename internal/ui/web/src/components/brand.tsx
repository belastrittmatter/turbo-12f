import { Link } from "react-router"

import { cn } from "@/lib/utils"

const TURBO_MARK_ICON_PATH =
  "M 12.580 10.840 C 12.812 10.376, 13.376 10, 13.840 10 L 18.232 10 C 18.696 10, 18.884 10.376, 18.652 10.840 L 16.048 16.048 L 11.536 16.048 L 10.330 18.460 C 10.098 18.924, 9.534 19.300, 9.070 19.300 L 4.750 19.300 C 4.286 19.300, 4.098 18.924, 4.330 18.460 L 6.490 14.140 C 6.722 13.676, 7.286 13.300, 7.750 13.300 L 11.350 13.300 Z M 19.420 21.160 C 19.188 21.624, 18.624 22, 18.160 22 L 13.768 22 C 13.304 22, 13.116 21.624, 13.348 21.160 L 15.952 15.952 L 20.464 15.952 L 21.670 13.540 C 21.902 13.076, 22.466 12.700, 22.930 12.700 L 27.250 12.700 C 27.714 12.700, 27.902 13.076, 27.670 13.540 L 25.510 17.860 C 25.278 18.324, 24.714 18.700, 24.250 18.700 L 20.650 18.700 Z"

export function BrandMark({ className = "size-6" }: { className?: string }) {
  return (
    <svg viewBox="0 0 32 32" className={className} role="img" aria-label="turbo-12f" fill="none">
      <rect width="32" height="32" rx="7" className="fill-primary" />
      <path className="fill-primary-foreground" d={TURBO_MARK_ICON_PATH} />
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
