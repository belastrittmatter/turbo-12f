import { ArrowsOut, CheckCircle, ChatCircleDots, Sparkle } from "@phosphor-icons/react"
import { useRef, useState } from "react"

import type { Form } from "@/api/client"
import type { MockUI } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { MockUIViewer, approvalTokens, approvedNotice, mockFrameUrl, mockTemplateLabels } from "@/components/mock-ui-viewer"

const THUMB_W = 1280
const THUMB_SCALE = 0.14

/**
 * The mock UI in the chat is one compact card: a live thumbnail of the page, what it is, and a button that opens the
 * full viewer outside the chat flow. Pins, comments and approval live in the viewer.
 */
export function MockUIStudio({
  id,
  mockUI,
  canApprove,
  earlyPreview = false,
  disabled,
  run,
  onSendFeedback,
  onSkipToPlan,
}: {
  id: string
  mockUI: MockUI
  repoSlug?: string
  canApprove: boolean
  earlyPreview?: boolean
  disabled: boolean
  run: (path: string, form?: Form, notice?: string) => Promise<boolean>
  onSendFeedback: (text: string) => void
  onSkipToPlan: () => void
}) {
  const [open, setOpen] = useState(false)
  const opener = useRef<HTMLButtonElement | null>(null)
  const first = mockUI.screens[0]?.id ?? "home"
  const [bg = "#e2e8f0", primary = "#6366f1", secondary = "#ec4899"] = mockUI.palette ?? []
  const waiting = mockUI.comments.filter((c) => !c.resolved && !c.submitted).length
  const title = mockUI.brand || mockUI.title

  const close = () => {
    setOpen(false)
    queueMicrotask(() => opener.current?.focus())
  }

  return (
    <>
      <Card className="border-primary/20 flex-row flex-wrap items-center gap-4 p-3 sm:p-4" aria-label="Mock UI">
        <div
          aria-hidden
          className="relative h-24 w-44 shrink-0 overflow-hidden rounded-lg border shadow-sm"
          style={{ background: `linear-gradient(135deg, ${primary}, ${secondary})`, borderColor: bg }}
        >
          <iframe
            title={`${title} preview`}
            src={mockFrameUrl(id, first, "desktop", mockUI.rev)}
            sandbox="allow-scripts"
            loading="lazy"
            tabIndex={-1}
            className="pointer-events-none absolute top-0 left-0 origin-top-left border-0 bg-white"
            style={{ width: THUMB_W, height: THUMB_W * 0.55, transform: `scale(${THUMB_SCALE})` }}
          />
        </div>

        <div className="min-w-0 flex-1 space-y-1.5">
          <div className="flex flex-wrap items-center gap-2">
            <Sparkle className="size-4 shrink-0" aria-hidden />
            <h2 className="truncate text-sm font-semibold">{earlyPreview ? "Early mock" : "Mock UI"}: {title}</h2>
            {mockUI.approved && (
              <Badge className="gap-1">
                <CheckCircle className="size-3" weight="fill" aria-hidden /> Approved
              </Badge>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <Badge variant="secondary">{mockTemplateLabels[mockUI.template] ?? "Mock UI"}</Badge>
            <Badge variant="outline">
              {mockUI.screens.length} {mockUI.screens.length === 1 ? "screen" : "screens"}
            </Badge>
            {mockUI.comments.length > 0 && (
              <Badge variant="outline" className="gap-1">
                <ChatCircleDots aria-hidden /> {mockUI.comments.length} {mockUI.comments.length === 1 ? "comment" : "comments"}
                {waiting > 0 && ` · ${waiting} to send`}
              </Badge>
            )}
          </div>
          <p className="text-muted-foreground text-xs text-pretty">
            Open the viewer to try desktop, tablet and phone sizes, click any spot to leave a comment, and send your changes to the factory.
          </p>
        </div>

        <div className="flex shrink-0 flex-wrap items-center gap-2">
          <Button ref={opener} type="button" size="sm" onClick={() => setOpen(true)}>
            <ArrowsOut aria-hidden /> Open mock viewer
          </Button>
          {canApprove && !mockUI.approved && !earlyPreview && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={disabled}
              onClick={() => void run(`/api/c/${id}/mock-ui/approve`, { tokens: approvalTokens(mockUI) }, approvedNotice)}
            >
              <CheckCircle aria-hidden /> Approve
            </Button>
          )}
          {!mockUI.approved && !earlyPreview && (
            <Button type="button" size="sm" variant="ghost" disabled={disabled} onClick={onSkipToPlan}>
              Skip to plan &amp; confirm
            </Button>
          )}
        </div>
      </Card>

      {open && (
        <MockUIViewer id={id} mockUI={mockUI} disabled={disabled} canApprove={canApprove && !earlyPreview} run={run} onSendFeedback={onSendFeedback} onClose={close} />
      )}
    </>
  )
}
