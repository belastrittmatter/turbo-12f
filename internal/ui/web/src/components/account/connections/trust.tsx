import { ArrowSquareOut } from "@phosphor-icons/react"

import { cn } from "@/lib/utils"

export const securityDocsUrl = "https://github.com/huyle-gradion/turbo-12f/blob/main/docs/connections-security.md"

export function SecurityNote({ className }: { className?: string }) {
  return (
    <p className={cn("text-muted-foreground text-xs text-pretty", className)}>
      Sealed on the server, never shown again, used only for runs you start.{" "}
      <a href={securityDocsUrl} target="_blank" rel="noopener noreferrer" className="text-foreground inline-flex items-center gap-1 underline underline-offset-4">
        Read how connections are secured <ArrowSquareOut className="size-3" aria-hidden />
      </a>
    </p>
  )
}
