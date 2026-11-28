import type { CSSProperties } from "react"
import { Toaster as Sonner, toast as sonnerToast } from "sonner"

import { useApp } from "@/lib/store"

const toasterStyle = {
  "--normal-bg": "var(--popover)",
  "--normal-text": "var(--popover-foreground)",
  "--normal-border": "var(--border)",
  "--border-radius": "var(--radius-xl)",
} as CSSProperties

export function Toaster({ besideBubble = false }: { besideBubble?: boolean }) {
  const scheme = useApp((s) => s.scheme)
  return (
    <Sonner
      theme={scheme}
      position={besideBubble ? "top-right" : "bottom-right"}
      closeButton
      visibleToasts={3}
      style={toasterStyle}
      offset={besideBubble ? { top: 64 } : undefined}
      toastOptions={{ classNames: { toast: "font-sans text-sm shadow-lg", description: "text-muted-foreground" } }}
    />
  )
}

export const toast = {
  success: (message: string) => sonnerToast.success(message),
  error: (message: string, description?: string) => sonnerToast.error(message, description ? { description } : undefined),
  info: (message: string) => sonnerToast(message),
}
