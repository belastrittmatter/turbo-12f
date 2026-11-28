import { Paperclip } from "@phosphor-icons/react"
import { useRef } from "react"
import { toast } from "@/components/optics/sonner"
import { Button } from "@/components/optics/button"
import { attachAccept, readAttachment } from "@/lib/attach"

export function AttachMarkdown({ onText, disabled }: { onText: (text: string, name: string) => void; disabled?: boolean }) {
  const input = useRef<HTMLInputElement>(null)
  return (
    <>
      <input
        ref={input}
        type="file"
        accept={attachAccept}
        className="sr-only"
        tabIndex={-1}
        aria-hidden
        onChange={async (e) => {
          const file = e.target.files?.[0]
          e.target.value = ""
          if (!file) return
          try {
            onText(await readAttachment(file), file.name)
            toast.success(`${file.name} added. Read it over, then send.`)
          } catch (err) {
            toast.error(err instanceof Error ? err.message : "The file could not be read.")
          }
        }}
      />
      <Button type="button" variant="ghost" size="lg" disabled={disabled} onClick={() => input.current?.click()}>
        <Paperclip aria-hidden /> Attach Markdown
      </Button>
    </>
  )
}
