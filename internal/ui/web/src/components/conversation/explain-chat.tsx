import { PaperPlaneRight } from "@phosphor-icons/react"
import { useEffect, useId, useRef, useState, type FormEvent } from "react"

import { api, ApiError } from "@/api/client"
import { ConnectGate, useCan } from "@/components/connect-gate"
import { Button } from "@/components/optics/button"
import { Label } from "@/components/optics/label"
import { Spinner } from "@/components/optics/spinner"
import { Textarea } from "@/components/optics/textarea"
import { cn } from "@/lib/utils"

type Turn = { role: "user" | "assistant"; content: string }

const laneStarters = ["Why did it stop?", "What should I do?"]
const jobStarters = ["Why did this fail?", "What should I do?"]

const maxQuestion = 2000

const noAgent = "Connect agy or omp under Your connections to ask the factory why."

/** "Ask why": questions about a failed job or stopped part, answered by the person's own agent from what the factory recorded. Read-only. */
export function ExplainChat({ id, lane, laneTitle }: { id: string; lane: string; laneTitle: string }) {
  const can = useCan().startConversation
  const [turns, setTurns] = useState<Turn[]>([])
  const [text, setText] = useState("")
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<ApiError | null>(null)
  const fieldId = useId()
  const end = useRef<HTMLDivElement>(null)
  const starters = lane ? laneStarters : jobStarters

  useEffect(() => {
    end.current?.scrollIntoView?.({ block: "nearest" })
  }, [turns, pending])

  if (!can.allowed) return <ConnectGate reason={can.reason ?? noAgent} action="Connect an AI" />

  async function ask(question: string) {
    const q = question.trim()
    if (q === "" || pending) return
    const history = turns.slice(-6)
    setTurns((t) => [...t, { role: "user", content: q }])
    setText("")
    setError(null)
    setPending(true)
    try {
      const reply = await api.post<{ answer: string }>(`/api/c/${id}/explain`, { lane, question: q, history: JSON.stringify(history) })
      setTurns((t) => [...t, { role: "assistant", content: reply.answer }])
    } catch (err) {
      setError(err instanceof ApiError ? err : new ApiError(0, "Something went wrong. Try again."))
    } finally {
      setPending(false)
    }
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    void ask(text)
  }

  const needsAgent = error?.status === 409

  return (
    <div className="bg-muted/25 grid gap-3 rounded-lg border p-3" role="group" aria-label={`Ask why about ${laneTitle}`}>
      {turns.length > 0 && (
        <div role="log" aria-live="polite" className="grid max-h-80 gap-2 overflow-y-auto pr-1">
          {turns.map((t, i) => (
            <p key={i} className={cn("max-w-[92%] rounded-lg px-3 py-2 text-sm text-pretty break-words whitespace-pre-wrap", t.role === "user" ? "bg-secondary justify-self-end" : "bg-card border justify-self-start")}>
              {t.content}
            </p>
          ))}
          {pending && (
            <div className="text-muted-foreground flex items-center gap-2 text-xs">
              <Spinner size="size-3.5" aria-hidden /> Reading what the factory recorded
            </div>
          )}
          <div ref={end} />
        </div>
      )}
      {turns.length === 0 && (
        <div className="flex flex-wrap gap-1.5">
          {starters.map((s) => (
            <Button key={s} variant="outline" size="sm" disabled={pending} onClick={() => void ask(s)}>
              {s}
            </Button>
          ))}
        </div>
      )}
      {error && (needsAgent ? <ConnectGate reason={error.message} action="Connect an AI" /> : <p role="alert" className="text-danger text-xs text-pretty">{error.message}</p>)}
      <form onSubmit={submit} className="grid gap-1.5">
        <Label htmlFor={fieldId} className="text-muted-foreground text-xs font-normal">
          {lane ? "Ask about this part." : "Ask about this error."} Your agent only reads what the factory recorded; it changes nothing.
        </Label>
        <div className="flex items-end gap-2">
          <Textarea
            id={fieldId}
            value={text}
            maxLength={maxQuestion}
            rows={2}
            disabled={pending}
            placeholder="For example: is this a problem with my project or with the factory?"
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) submit(e)
            }}
            className="min-h-0 flex-1"
          />
          <Button type="submit" size="icon" aria-label="Send question" disabled={pending || text.trim() === ""}>
            <PaperPlaneRight aria-hidden />
          </Button>
        </div>
      </form>
    </div>
  )
}
