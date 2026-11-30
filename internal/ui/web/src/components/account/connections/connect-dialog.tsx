import { useState, type SyntheticEvent } from "react"

import { api, ApiError } from "@/api/client"
import type { ConnectionKind, ConnectionView } from "@/api/types"
import { CommandCopyBar } from "@/components/account/connections/command"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Textarea } from "@/components/optics/textarea"

type Pasted = Exclude<ConnectionKind, "github">

const forms: Record<Pasted, { description: string; steps: { text: string; command?: string }[] }> = {
  agy: {
    description: "Runs that use agy sign in with your Google account. Paste the token file agy saved when you signed in.",
    steps: [
      { text: "Sign in once with agy on your computer. Then print its token file as one line:", command: "base64 -w0 ~/.gemini/antigravity-cli/antigravity-oauth-token" },
    ],
  },
  omp: {
    description: "Runs that use omp sign in with your own models. Paste the sign-in file omp saved.",
    steps: [
      { text: "Run omp with the factory's profile, type /login and sign in:", command: "omp --profile t12-worker" },
      { text: "Then print the sign-in file:", command: "cat ~/.omp/profiles/t12-worker/auth.json" },
    ],
  },
  claude: {
    description: "Runs that use Claude, and direct conversation turns, are billed to your Anthropic account.",
    steps: [{ text: "Create a key in the Anthropic console (Settings, API keys) and paste it here. It starts with sk-ant-." }],
  },
}

/** Paste one connection. The credential is sent once, sealed on the server, and never shown again. */
export function ConnectDialog({
  connection,
  open,
  onOpenChange,
  onChanged,
}: {
  connection: ConnectionView & { kind: Pasted }
  open: boolean
  onOpenChange: (open: boolean) => void
  onChanged: (notice: string) => void
}) {
  const [secret, setSecret] = useState("")
  const [scope, setScope] = useState("")
  const [working, setWorking] = useState(false)
  const [error, setError] = useState("")
  const { kind, name } = connection
  const spec = forms[kind]

  const close = (next: boolean) => {
    if (working) return
    if (!next) {
      setSecret("")
      setScope("")
      setError("")
    }
    onOpenChange(next)
  }

  const form = (): Record<string, string> => {
    if (kind === "agy") return { token: secret, scope }
    if (kind === "omp") return { authJson: secret }
    return { apiKey: secret }
  }

  const run = async (path: string, body: Record<string, string>) => {
    setWorking(true)
    setError("")
    try {
      const res = await api.post<{ notice?: string }>(path, body)
      setSecret("")
      setScope("")
      onChanged(res.notice ?? `${name} is connected.`)
      onOpenChange(false)
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "That did not save. Try again.")
    } finally {
      setWorking(false)
    }
  }

  const submit = (e: SyntheticEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (secret.trim() === "") {
      setError(`Paste your ${name} credential first.`)
      return
    }
    void run(`/api/connections/${kind}`, form())
  }

  const fieldId = `connection-${kind}`
  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogPopup containerClassName="max-w-lg gap-5">
        <form onSubmit={submit} className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-4" autoComplete="off">
          <DialogHeader>
            <DialogTitle>{connection.connected ? `Replace your ${name} connection` : `Connect ${name}`}</DialogTitle>
            <DialogDescription>{spec.description}</DialogDescription>
          </DialogHeader>
          <ol className="grid grid-cols-[minmax(0,1fr)] gap-2 text-sm">
            {spec.steps.map((step) => (
              <li key={step.text} className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1.5">
                <span className="text-muted-foreground text-pretty">{step.text}</span>
                {step.command && <CommandCopyBar command={step.command} label={`Copy the ${name} command`} className="bg-muted/40" />}
              </li>
            ))}
          </ol>
          <div className="grid gap-1.5">
            <Label htmlFor={fieldId}>{kind === "claude" ? "Anthropic API key" : kind === "agy" ? "agy token" : "omp sign-in file"}</Label>
            {kind === "claude" ? (
              <Input id={fieldId} type="password" value={secret} onChange={(e) => setSecret(e.target.value)} autoComplete="off" spellCheck={false} placeholder="sk-ant-…" autoFocus />
            ) : (
              <Textarea id={fieldId} value={secret} onChange={(e) => setSecret(e.target.value)} rows={4} spellCheck={false} autoComplete="off" className="field-sizing-fixed font-mono text-xs break-all" autoFocus />
            )}
          </div>
          {kind === "agy" && (
            <div className="grid gap-1.5">
              <Label htmlFor="connection-agy-scope">
                Credential scope <span className="text-muted-foreground font-normal">(only if agy created one)</span>
              </Label>
              <Textarea
                id="connection-agy-scope"
                value={scope}
                onChange={(e) => setScope(e.target.value)}
                rows={2}
                spellCheck={false}
                autoComplete="off"
                className="field-sizing-fixed font-mono text-xs break-all"
                placeholder="base64 -w0 ~/.config/antigravity/credential-user-scope"
              />
            </div>
          )}
          <p className="text-muted-foreground text-xs text-pretty">It is sealed on the server and used only for runs you start. It is never shown again.</p>
          {error && (
            <Alert variant="destructive">
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}
          <DialogFooter>
            {connection.connected && (
              <Button type="button" variant="ghost" className="text-danger sm:mr-auto" disabled={working} onClick={() => void run(`/api/connections/${kind}/remove`, {})}>
                Disconnect {name}
              </Button>
            )}
            <DialogClose render={<Button type="button" variant="outline" disabled={working} />}>Cancel</DialogClose>
            <Button type="submit" disabled={working}>
              {working ? "Saving…" : connection.connected ? "Replace" : "Connect"}
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  )
}
