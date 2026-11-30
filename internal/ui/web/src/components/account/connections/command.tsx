import { CopyButton } from "@/components/ui-kit"
import { cn } from "@/lib/utils"

/** A shell command a person copies and runs on their own machine. */
export function CommandCopyBar({ command, label = "Copy command", className }: { command: string; label?: string; className?: string }) {
  return (
    <div className={cn("flex items-center justify-between gap-2 rounded-md border px-2 py-1 font-mono text-[0.75rem]", className)}>
      <span className="min-w-0 break-all">
        {command}
      </span>
      <CopyButton text={command} label={label} />
    </div>
  )
}
