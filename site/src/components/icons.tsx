type P = { className?: string }
const base = { viewBox: "0 0 16 16", width: 16, height: 16, fill: "none", stroke: "currentColor", strokeWidth: 1.6, strokeLinecap: "round", strokeLinejoin: "round", "aria-hidden": true } as const

export const Check = ({ className }: P) => (
  <svg {...base} className={className}>
    <path d="M3.5 8.5l3 3 6-7" />
  </svg>
)
export const Ring = ({ className }: P) => (
  <svg {...base} className={className}>
    <circle cx="8" cy="8" r="5" />
  </svg>
)
export const Cross = ({ className }: P) => (
  <svg {...base} className={className}>
    <path d="M4 4l8 8M12 4l-8 8" />
  </svg>
)
export const Pause = ({ className }: P) => (
  <svg {...base} className={className}>
    <path d="M5.5 3.5v9M10.5 3.5v9" />
  </svg>
)
export const Play = ({ className }: P) => (
  <svg {...base} className={className}>
    <path d="M5 3.5l7 4.5-7 4.5z" fill="currentColor" />
  </svg>
)
export const Arrow = ({ className }: P) => (
  <svg {...base} className={className}>
    <path d="M3 8h10M9 4l4 4-4 4" />
  </svg>
)
export const Github = ({ className }: P) => (
  <svg viewBox="0 0 16 16" width="16" height="16" fill="currentColor" aria-hidden="true" className={className}>
    <path d="M8 .2a8 8 0 0 0-2.53 15.6c.4.07.55-.17.55-.38v-1.4c-2.23.48-2.7-1.07-2.7-1.07-.36-.92-.89-1.17-.89-1.17-.73-.5.05-.49.05-.49.8.06 1.23.83 1.23.83.72 1.22 1.88.87 2.34.66.07-.52.28-.87.5-1.07-1.78-.2-3.65-.89-3.65-3.95 0-.87.31-1.59.83-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82a7.6 7.6 0 0 1 4 0c1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.28.82 2.15 0 3.07-1.87 3.75-3.66 3.95.29.25.54.73.54 1.48v2.2c0 .21.15.46.55.38A8 8 0 0 0 8 .2z" />
  </svg>
)
export const Plus = ({ className }: P) => (
  <svg {...base} className={className}>
    <path d="M8 3v10M3 8h10" />
  </svg>
)
export const Sparkle = ({ className }: P) => (
  <svg {...base} className={className}>
    <path d="M8 2.5l1.4 3.6 3.6 1.4-3.6 1.4L8 12.5 6.6 8.9 3 7.5l3.6-1.4z" />
  </svg>
)
export const Merge = ({ className }: P) => (
  <svg {...base} className={className}>
    <circle cx="4.5" cy="3.5" r="1.5" />
    <circle cx="4.5" cy="12.5" r="1.5" />
    <circle cx="11.5" cy="8" r="1.5" />
    <path d="M4.5 5v6M6 3.5c3 0 5.5 1 5.5 3" />
  </svg>
)
