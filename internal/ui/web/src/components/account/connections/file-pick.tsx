import { FileArrowUp, X } from "@phosphor-icons/react"
import { useRef, useState } from "react"

import { CopyButton } from "@/components/ui-kit"
import { Button } from "@/components/optics/button"

type OS = "mac" | "windows" | "linux"

/** Which file window the person will see. Only the wording of the steps depends on it. */
export function detectOS(nav: { userAgent: string; userAgentData?: { platform?: string } } = navigator): OS {
  const p = `${nav.userAgentData?.platform ?? ""} ${nav.userAgent}`.toLowerCase()
  if (p.includes("mac")) return "mac"
  if (p.includes("win")) return "windows"
  return "linux"
}

/** The path as that system's file window accepts it typed in: `~` on Linux and macOS, `%USERPROFILE%` on Windows. */
export function pathFor(os: OS, path: string): string {
  if (os !== "windows") return path
  return path.replace(/^~/, "%USERPROFILE%").replaceAll("/", "\\")
}

/** Steps that open a hidden dot folder in the file window, by typing the path instead of browsing to it. */
export function stepsFor(os: OS): string {
  switch (os) {
    case "mac":
      return "In the file window press ⌘⇧G, paste the path and press Return. To browse instead, ⌘⇧. shows hidden folders."
    case "windows":
      return "Paste the path into the File name box and press Enter."
    case "linux":
      return "In the file window press Ctrl+L, paste the path and press Enter. To browse instead, Ctrl+H shows hidden folders."
  }
}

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
 * `path` is where the tool saves the file (with `~`); sign-in files sit in dot folders that file windows hide, so the
 * page offers the path to copy and the keys that open it.
 */
export function FilePick({ id, label, hint, path, as, onValue }: { id: string; label: string; hint?: string; path: string; as: "base64" | "text"; onValue: (value: string) => void }) {
  const os = detectOS()
  const where = pathFor(os, path)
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
      {!chosen && (
        <div className="bg-muted/40 grid gap-1 rounded-md border px-3 py-2">
          <div className="flex items-center gap-2">
            <code className="min-w-0 flex-1 font-mono text-xs break-all">{where}</code>
            <CopyButton text={where} label={`Copy the path of ${label}`} />
          </div>
          <p className="text-muted-foreground text-xs text-pretty">{stepsFor(os)}</p>
        </div>
      )}
      {hint && <p className="text-muted-foreground text-xs text-pretty">{hint}</p>}
      {problem && (
        <p role="alert" className="text-danger text-xs">
          {problem}
        </p>
      )}
    </div>
  )
}
