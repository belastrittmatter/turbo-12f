import { FileArrowUp, X } from "@phosphor-icons/react"
import { useRef, useState } from "react"

import { Button } from "@/components/optics/button"

const maxBytes = 48 * 1024

const kb = (n: number): string => `${Math.max(1, Math.round(n / 1024)).toLocaleString("en-US")} KB`

/** Reads the bytes of a file as base64, so a sign-in file that is not text still arrives whole. */
async function readBase64(file: File): Promise<string> {
  const bytes = new Uint8Array(await file.arrayBuffer())
  let bin = ""
  for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000))
  return btoa(bin)
}

/**
 * Choose a sign-in file instead of pasting its contents. The file is read in the browser; only its contents go to the
 * server, to be sealed. `as` says how the server wants it: "base64" for agy's binary-safe files, "text" for JSON.
 */
export function FilePick({ id, label, hint, as, onValue }: { id: string; label: string; hint: string; as: "base64" | "text"; onValue: (value: string) => void }) {
  const input = useRef<HTMLInputElement>(null)
  const [chosen, setChosen] = useState<{ name: string; size: number } | null>(null)
  const [problem, setProblem] = useState("")

  const choose = async (file: File | undefined) => {
    if (!file) return
    if (file.size === 0 || file.size > maxBytes) {
      setProblem(file.size === 0 ? "That file is empty." : "That file is too large to be a sign-in file.")
      return
    }
    setProblem("")
    onValue(as === "base64" ? await readBase64(file) : await file.text())
    setChosen({ name: file.name, size: file.size })
  }

  return (
    <div className="grid gap-1.5">
      <label htmlFor={id} className="text-sm font-medium">
        {label}
      </label>
      <input id={id} ref={input} type="file" className="sr-only" onChange={(e) => void choose(e.target.files?.[0])} />
      {chosen ? (
        <div className="bg-muted/50 flex items-center justify-between gap-2 rounded-md border px-3 py-2 text-sm">
          <span className="min-w-0 truncate">
            <span className="font-mono text-xs">{chosen.name}</span> <span className="text-muted-foreground">· {kb(chosen.size)}, ready to seal</span>
          </span>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            aria-label={`Forget ${chosen.name}`}
            onClick={() => {
              setChosen(null)
              onValue("")
              if (input.current) input.current.value = ""
            }}
          >
            <X aria-hidden />
          </Button>
        </div>
      ) : (
        <Button type="button" variant="outline" className="justify-start" onClick={() => input.current?.click()}>
          <FileArrowUp aria-hidden /> Choose file
        </Button>
      )}
      <p className="text-muted-foreground text-xs text-pretty">{hint}</p>
      {problem && (
        <p role="alert" className="text-danger text-xs">
          {problem}
        </p>
      )}
    </div>
  )
}
