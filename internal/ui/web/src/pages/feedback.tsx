import { ChatCircleDots, Copy } from "@phosphor-icons/react"
import { useState } from "react"
import { Link } from "react-router"

import { api, ApiError } from "@/api/client"
import type { FeedbackItem, FeedbackPage, FeedbackStatus } from "@/api/types"
import { ImagePreviewDialog, MessageImages, type PreviewImage } from "@/components/image-attachments"
import { Button } from "@/components/optics/button"
import { Empty, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { toast } from "@/components/optics/sonner"
import { Tip } from "@/components/optics/tooltip"
import { Loaded, PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { StatusDot } from "@/components/status"
import { MetricCell, MetricRow, Tile } from "@/components/ui-kit"
import { feedbackIssueMarkdown, feedbackStatusInfo, feedbackStatuses } from "@/lib/feedback"
import { formatAgoAt } from "@/lib/format"
import { usePage } from "@/lib/use-page"

type Filter = FeedbackStatus | "all"

const nothing: Record<Filter, string> = { new: "Nothing new.", seen: "Nothing seen and waiting.", done: "Nothing done yet.", all: "No feedback yet." }

function Meta({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <span className="inline-flex max-w-full min-w-0 items-baseline gap-1">
      <span className="text-muted-foreground shrink-0 whitespace-nowrap">{label}</span>
      <span className="min-w-0 break-all">{children}</span>
    </span>
  )
}

function Words({ label, text }: { label: string; text: string }) {
  return (
    <div className="grid gap-0.5">
      <h3 className="text-muted-foreground text-xs font-medium">{label}</h3>
      <p className="text-sm break-words whitespace-pre-wrap text-pretty">{text}</p>
    </div>
  )
}

function StatusWord({ status }: { status: FeedbackStatus }) {
  const info = feedbackStatusInfo(status)
  return (
    <span className="inline-flex items-center gap-1.5 text-xs font-medium">
      <StatusDot tone={info.tone} />
      {info.label}
    </span>
  )
}

function Report({ item, onChanged, onPreview }: { item: FeedbackItem; onChanged: () => void; onPreview: (img: PreviewImage) => void }) {
  const [pending, setPending] = useState(false)
  const who = item.name && item.name !== item.email ? item.name : item.email
  const setStatus = async (status: FeedbackStatus) => {
    if (status === item.status || pending) return
    setPending(true)
    try {
      await api.post(`/api/feedback/${item.id}/status`, { status })
      onChanged()
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : "The status was not changed. Try again.")
    } finally {
      setPending(false)
    }
  }
  const copy = () =>
    void navigator.clipboard.writeText(feedbackIssueMarkdown(item, window.location.origin)).then(
      () => toast.success("Copied as an issue."),
      () => toast.error("Could not copy."),
    )
  const statusItems = feedbackStatuses.map((s) => ({ value: s.value, label: s.label }))
  return (
    <li className="bg-card grid min-w-0 gap-3 rounded-xl border p-4 shadow-xs">
      <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
        <div className="min-w-0">
          <StatusWord status={item.status} />
          <p className="mt-0.5 text-sm font-medium break-all">{who}</p>
          <p className="text-muted-foreground text-xs">
            {item.name && item.name !== item.email && <span className="break-all">{item.email} · </span>}
            <Tip label={new Date(item.at).toLocaleString()}>
              <time dateTime={item.at}>{formatAgoAt(item.at)}</time>
            </Tip>
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Select value={item.status} onValueChange={(v) => void setStatus(v as FeedbackStatus)} items={statusItems} disabled={pending}>
            <SelectTrigger aria-label={`Status of the report from ${who}`} size="sm" className="w-28">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {statusItems.map((s) => (
                <SelectItem key={s.value} value={s.value}>
                  {s.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Button type="button" variant="outline" size="sm" onClick={copy}>
            <Copy aria-hidden /> Copy as issue
          </Button>
        </div>
      </div>
      <Words label="What went wrong" text={item.wentWrong} />
      <Words label="Trying to do" text={item.goal} />
      {item.suggestion && <Words label="Their fix" text={item.suggestion} />}
      {item.pictures.length > 0 && <MessageImages images={item.pictures} hasText={false} onPreview={onPreview} />}
      {item.detail && (
        <details className="text-muted-foreground text-xs">
          <summary className="font-medium">Technical details</summary>
          <pre className="bg-muted mt-1.5 overflow-auto rounded-md p-2 font-mono whitespace-pre-wrap break-words">{item.detail}</pre>
        </details>
      )}
      <p className="text-muted-foreground flex flex-wrap gap-x-3 gap-y-1 border-t pt-2.5 text-xs">
        {item.team && <Meta label="Team">{item.team}</Meta>}
        {item.page && (
          <Meta label="Page">
            <Link to={item.page} className="text-foreground font-mono underline underline-offset-4">
              {item.page}
            </Link>
          </Meta>
        )}
        {item.project && <Meta label="Project">{item.project}</Meta>}
        {item.version && <Meta label="Version"><span className="font-mono">{item.version}</span></Meta>}
        {item.browser && <Meta label="Browser">{item.browser}</Meta>}
      </p>
    </li>
  )
}

export function FeedbackPageView() {
  const [filter, setFilter] = useState<Filter>("new")
  const [preview, setPreview] = useState<PreviewImage | null>(null)
  const page = usePage<FeedbackPage>(`/api/feedback?status=${filter}`)
  return (
    <PageBody>
      <PageHeader title="Feedback" description="What people sent with Report a problem, newest first." />
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => (
          <div className="grid gap-4">
            <Tile id="feedback-reports" title="Reports">
              <MetricRow label="Filter by status" tabs className="-mb-4 grid-cols-2 overflow-hidden rounded-b-xl border-b-0 @3xl/main:grid-cols-4 [&>*:nth-last-child(-n+2)]:border-b-0 @3xl/main:[&>*]:border-b-0">
                <MetricCell label="All" value={d.counts.new + d.counts.seen + d.counts.done} selected={filter === "all"} onSelect={() => setFilter("all")} />
                {feedbackStatuses.map((s) => (
                  <MetricCell key={s.value} label={s.label} value={d.counts[s.value]} selected={filter === s.value} onSelect={() => setFilter(s.value)} />
                ))}
              </MetricRow>
            </Tile>
            {d.items.length === 0 ? (
              <Empty className="border">
                <EmptyHeader>
                  <EmptyMedia variant="icon">
                    <ChatCircleDots />
                  </EmptyMedia>
                  <EmptyTitle>{nothing[filter]}</EmptyTitle>
                </EmptyHeader>
              </Empty>
            ) : (
              <ul className="grid gap-3" aria-label="Reports, newest first">
                {d.items.map((item) => (
                  <Report key={item.id} item={item} onChanged={page.refetch} onPreview={setPreview} />
                ))}
              </ul>
            )}
            {d.more && <p className="text-muted-foreground text-center text-xs">Showing the newest {d.items.length}.</p>}
          </div>
        )}
      </Loaded>
      <ImagePreviewDialog image={preview} onClose={() => setPreview(null)} />
    </PageBody>
  )
}
