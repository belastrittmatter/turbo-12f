import { ArrowSquareOut, X } from "@phosphor-icons/react"
import { useState, type ReactNode, type SyntheticEvent } from "react"

import { api, ApiError } from "@/api/client"
import type { ConnectionView } from "@/api/types"
import { FilePick } from "@/components/account/connections/file-pick"
import { gcpProblem } from "@/components/account/connections/model"
import { TrustNotes } from "@/components/account/connections/trust"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Textarea } from "@/components/optics/textarea"
import { CopyButton } from "@/components/ui-kit"
import { cn } from "@/lib/utils"

/** agy writes its sign-in to ~/.gemini/antigravity-cli/antigravity-oauth-token only when no D-Bus session bus (and so
 * no keyring) is reachable; pointing the bus at nothing for one run makes a desktop sign-in land in that file. */
const agyFileCommand = "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent agy"

export type PastedKind = "agy" | "omp"

type Draft = { apiKey: string; anthropicKey: string; openaiKey: string; authJson: string; tokenFile: string; token: string; scopeFile: string; project: string; location: string }
const empty: Draft = { apiKey: "", anthropicKey: "", openaiKey: "", authJson: "", tokenFile: "", token: "", scopeFile: "", project: "", location: "" }

/** The three ways agy runs: on a key, on the person's own Google account, or on a Google Cloud project's licence. */
type AgyWay = "key" | "signin" | "project"

function Link({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a href={href} target="_blank" rel="noopener noreferrer" className="text-foreground inline-flex items-center gap-1 underline underline-offset-4">
      {children} <ArrowSquareOut className="size-3" aria-hidden />
    </a>
  )
}

function Key({ id, label, value, onChange, placeholder, help }: { id: string; label: string; value: string; onChange: (v: string) => void; placeholder: string; help: ReactNode }) {
  return (
    <div className="grid gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      <Input id={id} type="password" value={value} onChange={(e) => onChange(e.target.value)} autoComplete="off" spellCheck={false} placeholder={placeholder} />
      <p className="text-muted-foreground text-xs text-pretty">{help}</p>
    </div>
  )
}

/**
 * Connect agy or omp. An API key is the recommended way: a person makes one for the factory, limits its spending and
 * deletes it whenever they like. A sign-in file is the other way, chosen from disk, never typed out. Whatever is sent
 * is sealed on the server and never shown again.
 */
export function ConnectDialog({ connection, kind, onOpenChange, onChanged }: { connection: ConnectionView; kind: PastedKind; onOpenChange: (open: boolean) => void; onChanged: (notice: string) => void }) {
  const [draft, setDraft] = useState<Draft>(empty)
  const [agyWay, setAgyWay] = useState<AgyWay>("key")
  const holds = connection.provides ?? []
  const holdsSignIn = holds.some((p) => p.field === "oauth_token")
  const [pasteInstead, setPasteInstead] = useState(false)
  const [working, setWorking] = useState(false)
  const [error, setError] = useState("")
  const name = connection.name
  const set = (patch: Partial<Draft>) => setDraft((d) => ({ ...d, ...patch }))

  const close = (next: boolean) => {
    if (working) return
    if (!next) {
      setDraft(empty)
      setError("")
    }
    onOpenChange(next)
  }

  const run = async (path: string, body: Record<string, string>, closeAfter: boolean) => {
    setWorking(true)
    setError("")
    try {
      const res = await api.post<{ notice?: string }>(path, body)
      setDraft(empty)
      onChanged(res.notice ?? `${name} is connected.`)
      if (closeAfter) onOpenChange(false)
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "That did not save. Try again.")
    } finally {
      setWorking(false)
    }
  }

  const submit = (e: SyntheticEvent<HTMLFormElement>) => {
    e.preventDefault()
    const body: Record<string, string> = {}
    if (kind === "agy") {
      if (agyWay === "key") body.apiKey = draft.apiKey
      else {
        if (draft.tokenFile) body.tokenFile = draft.tokenFile
        else if (draft.token.trim()) body.token = draft.token
        if (draft.scopeFile) body.scopeFile = draft.scopeFile
        if (agyWay === "project") {
          const problem = gcpProblem(draft.project, draft.location)
          if (problem) {
            setError(problem)
            return
          }
          body.gcpProject = draft.project.trim()
          if (draft.location.trim()) body.gcpLocation = draft.location.trim()
          if (!body.tokenFile && !body.token && !holdsSignIn) {
            setError("Choose your Google sign-in file as well: the project is the licence it runs under.")
            return
          }
        }
      }
    } else {
      if (draft.anthropicKey.trim()) body.anthropicKey = draft.anthropicKey
      if (draft.openaiKey.trim()) body.openaiKey = draft.openaiKey
      if (draft.authJson.trim()) body.authJson = draft.authJson
    }
    if (Object.keys(body).length === 0 || Object.values(body).every((v) => v.trim() === "")) {
      setError(kind === "agy" ? (agyWay === "key" ? "Paste your Gemini API key first." : "Choose your Google sign-in file first.") : "Add a key or choose a sign-in file first.")
      return
    }
    void run(`/api/connections/${kind}`, body, true)
  }

  return (
    <Dialog open onOpenChange={close}>
      <DialogPopup containerClassName="max-w-xl gap-5">
        <form onSubmit={submit} className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-4" autoComplete="off">
          <DialogHeader>
            <DialogTitle>{connection.connected ? `Manage your ${name} connection` : `Connect ${name}`}</DialogTitle>
            <DialogDescription>
              {kind === "agy"
                ? "agy runs on Gemini. Give it a key made for this factory, or sign in with Google: with your personal account, or under the licence of your Google Cloud project."
                : "omp runs on Anthropic and OpenAI models. Add a key for each provider you want to use, or use omp's own sign-in."}
            </DialogDescription>
          </DialogHeader>

          <div className="grid max-h-[calc(100dvh-16rem)] min-w-0 grid-cols-[minmax(0,1fr)] gap-4 overflow-y-auto pr-1">
            <TrustNotes compact />

            {connection.connected && holds.length > 0 && (
              <div className="grid gap-1.5">
                <span className="text-sm font-medium">Connected now</span>
                <ul className="flex flex-wrap gap-2" aria-label="What is connected">
                  {holds.map((p) => (
                    <li key={p.field} className="bg-muted/50 inline-flex items-center gap-1 rounded-full border py-0.5 pr-1 pl-3 text-xs">
                      {p.title}
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        disabled={working}
                        aria-label={`Remove ${p.title}`}
                        onClick={() => void run(`/api/connections/${kind}/remove`, { part: p.field }, holds.length === 1)}
                      >
                        <X className="size-3" aria-hidden />
                      </Button>
                    </li>
                  ))}
                </ul>
              </div>
            )}

            {kind === "agy" ? (
              <>
                <div role="group" aria-label="How to connect agy" className="bg-muted/60 grid grid-cols-3 rounded-lg border p-0.5">
                  {(
                    [
                      ["key", "Gemini API key"],
                      ["signin", "Google sign-in"],
                      ["project", "Google Cloud project"],
                    ] as const
                  ).map(([way, text]) => (
                    <button
                      key={way}
                      type="button"
                      aria-pressed={agyWay === way}
                      onClick={() => setAgyWay(way)}
                      className={cn(
                        "focus-visible:ring-ring/50 rounded-md px-2 py-1.5 text-xs font-medium outline-none focus-visible:ring-2",
                        agyWay === way ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground",
                      )}
                    >
                      {text}
                      {way === "key" && <span className="text-muted-foreground ml-1 font-normal">(recommended)</span>}
                    </button>
                  ))}
                </div>
                {agyWay === "key" ? (
                  <Key
                    id="connection-agy-key"
                    label="Gemini API key"
                    value={draft.apiKey}
                    onChange={(v) => set({ apiKey: v })}
                    placeholder="AIza…"
                    help={
                      <>
                        Create one in <Link href="https://aistudio.google.com/apikey">Google AI Studio</Link>, just for this factory. You can set a quota and delete it any time.
                      </>
                    }
                  />
                ) : (
                  <div className="grid gap-3">
                    {agyWay === "signin" ? (
                      <p className="text-muted-foreground text-xs text-pretty">Runs use your personal Google account and its free or paid personal plan.</p>
                    ) : (
                      <>
                        <p className="text-muted-foreground text-xs text-pretty">
                          Runs use the Gemini Enterprise licence of a Google Cloud project instead of your personal account, and are billed to it. Your Google account needs a licence seat on that project.
                        </p>
                        <div className="grid gap-1.5">
                          <Label htmlFor="connection-agy-project">Google Cloud project ID</Label>
                          <Input
                            id="connection-agy-project"
                            value={draft.project}
                            onChange={(e) => set({ project: e.target.value })}
                            autoComplete="off"
                            spellCheck={false}
                            autoCapitalize="none"
                            placeholder="my-project-123"
                          />
                          <p className="text-muted-foreground text-xs text-pretty">
                            The project's ID, not its name or number: pick it in the <Link href="https://console.cloud.google.com/projectselector2/home/dashboard">Google Cloud console</Link>.
                          </p>
                        </div>
                        <div className="grid gap-1.5">
                          <Label htmlFor="connection-agy-location">Location (optional)</Label>
                          <Input
                            id="connection-agy-location"
                            value={draft.location}
                            onChange={(e) => set({ location: e.target.value })}
                            autoComplete="off"
                            spellCheck={false}
                            autoCapitalize="none"
                            placeholder="global"
                          />
                          <p className="text-muted-foreground text-xs text-pretty">Where the model runs: global, a multi-region such as us or eu, or a region such as europe-west4. Empty means global.</p>
                        </div>
                      </>
                    )}
                    {agyWay === "project" && holdsSignIn && !draft.tokenFile && !draft.token.trim() ? (
                      <p className="text-muted-foreground text-xs text-pretty">Your Google sign-in stays as it is. Choose a sign-in file below only to replace it.</p>
                    ) : null}
                    {pasteInstead ? (
                      <div className="grid gap-1.5">
                        <Label htmlFor="connection-agy-token">agy sign-in file contents</Label>
                        <Textarea id="connection-agy-token" value={draft.token} onChange={(e) => set({ token: e.target.value })} rows={4} spellCheck={false} className="field-sizing-fixed font-mono text-xs break-all" />
                      </div>
                    ) : (
                      <FilePick
                        id="connection-agy-file"
                        label="agy sign-in file"
                        as="base64"
                        path="~/.gemini/antigravity-cli/antigravity-oauth-token"
                        hint="agy writes this file only when it cannot use your system keyring. If the folder has no such file, see below."
                        onValue={(v) => set({ tokenFile: v })}
                      />
                    )}
                    {!pasteInstead && (
                      <div className="grid gap-1 rounded-md border px-3 py-2">
                        <p className="text-xs font-medium">No antigravity-oauth-token file?</p>
                        <p className="text-muted-foreground text-xs text-pretty">
                          On a desktop, agy keeps its sign-in in the system keyring, not in a file. Sign in once with the keyring turned off for that one run, and agy saves the file instead:
                        </p>
                        <div className="flex items-center gap-2">
                          <code className="min-w-0 flex-1 font-mono text-xs break-all">{agyFileCommand}</code>
                          <CopyButton text={agyFileCommand} label="Copy the sign-in command" />
                        </div>
                        <p className="text-muted-foreground text-xs text-pretty">Type /login in agy, finish in the browser, quit, then choose the file above. Your keyring sign-in is left as it is.</p>
                      </div>
                    )}
                    <button type="button" className="text-muted-foreground w-fit text-xs underline underline-offset-4" onClick={() => setPasteInstead((p) => !p)}>
                      {pasteInstead ? "Choose the file instead" : "Paste its contents instead"}
                    </button>
                    <FilePick
                      id="connection-agy-scope"
                      label="Credential scope (only if agy created one)"
                      as="base64"
                      path="~/.config/antigravity/credential-user-scope"
                      hint="Most people do not have this file; skip it if the path is not there."
                      onValue={(v) => set({ scopeFile: v })}
                    />
                    <p className="text-muted-foreground text-xs text-pretty">A sign-in file gives the factory the same access as your Google sign-in on this machine. Prefer an API key if you can.</p>
                  </div>
                )}
              </>
            ) : (
              <>
                <Key
                  id="connection-omp-anthropic"
                  label="Anthropic API key"
                  value={draft.anthropicKey}
                  onChange={(v) => set({ anthropicKey: v })}
                  placeholder="sk-ant-…"
                  help={
                    <>
                      For Claude models. Create one in the <Link href="https://console.anthropic.com/settings/keys">Anthropic console</Link>, just for this factory.
                    </>
                  }
                />
                <Key
                  id="connection-omp-openai"
                  label="OpenAI API key"
                  value={draft.openaiKey}
                  onChange={(v) => set({ openaiKey: v })}
                  placeholder="sk-…"
                  help={
                    <>
                      For GPT models. Create one on <Link href="https://platform.openai.com/api-keys">OpenAI's API keys page</Link>, with only the permissions it needs.
                    </>
                  }
                />
                <FilePick
                  id="connection-omp-file"
                  label="Or omp's own sign-in file"
                  as="text"
                  path="~/.omp/profiles/t12-worker/auth.json"
                  hint="omp saves it after `omp --profile t12-worker` and /login. A key above is safer: a sign-in file carries everything that sign-in can do."
                  onValue={(v) => set({ authJson: v })}
                />
              </>
            )}

          </div>
          {error && (
            <Alert variant="destructive">
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}
          <DialogFooter>
            {connection.connected && (
              <Button type="button" variant="ghost" className="text-danger sm:mr-auto" disabled={working} onClick={() => void run(`/api/connections/${kind}/remove`, {}, true)}>
                Disconnect {name}
              </Button>
            )}
            <DialogClose render={<Button type="button" variant="outline" disabled={working} />}>Cancel</DialogClose>
            <Button type="submit" disabled={working}>
              {working ? "Sealing…" : connection.connected ? "Save changes" : "Connect"}
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  )
}
