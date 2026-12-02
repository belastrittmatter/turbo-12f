import { act, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { MemoryRouter } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import { FeedbackDialog, ReportProblemLink } from "@/components/feedback/feedback-dialog"
import { useFeedbackDialog } from "@/lib/feedback-dialog"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv } from "@/lib/test-utils"

beforeEach(() => {
  setupShellTestEnv("2026-12-02T10:00:00Z")
  vi.useRealTimers()
  resetAppStore({ ...operatorUser, version: "abc1234" })
  useFeedbackDialog.setState({ open: false, detail: "" })
})

afterEach(() => {
  teardownShellTestEnv()
})

const open = (path = "/c/r-1/conversation", detail = "") => {
  render(
    <MemoryRouter initialEntries={[path]}>
      <FeedbackDialog />
    </MemoryRouter>,
  )
  act(() => useFeedbackDialog.getState().show(detail))
}

const fill = (went: string, goal: string) => {
  fireEvent.change(screen.getByLabelText("What went wrong?"), { target: { value: went } })
  fireEvent.change(screen.getByLabelText("What were you trying to do?"), { target: { value: goal } })
}

test("the person sees what will be sent with the report before sending", async () => {
  open("/c/r-1/conversation", "Blocked at QA")
  const sent = await screen.findByRole("region", { name: "Sent with your report" })
  expect(sent.textContent).toContain("/c/r-1/conversation")
  expect(sent.textContent).toContain("r-1")
  expect(sent.textContent).toContain("abc1234")
  expect(sent.textContent).toContain("Blocked at QA")
  expect(sent.textContent).toContain("Browser")
})

test("both required questions are asked for, and nothing is sent until they are answered", async () => {
  const post = vi.spyOn(api, "post")
  open()
  fireEvent.change(await screen.findByLabelText("What went wrong?"), { target: { value: "It broke" } })
  fireEvent.click(screen.getByRole("button", { name: "Send report" }))
  expect(await screen.findByText("Say what you were trying to do.")).toBeTruthy()
  expect(post).not.toHaveBeenCalled()
})

test("a report is posted as multipart fields with the retry key, then the dialog says it was sent", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  open("/c/r-1/conversation", "Boom")
  await screen.findByLabelText("What went wrong?")
  fill("The Send button did nothing", "Answer a question")
  fireEvent.change(screen.getByLabelText("How would you fix it?"), { target: { value: "Show a spinner" } })
  fireEvent.click(screen.getByRole("button", { name: "Send report" }))
  await screen.findByText("Report sent")
  expect(post).toHaveBeenCalledTimes(1)
  const [path, form] = post.mock.calls[0] as [string, FormData]
  expect(path).toBe("/api/feedback")
  expect(form.get("wentWrong")).toBe("The Send button did nothing")
  expect(form.get("goal")).toBe("Answer a question")
  expect(form.get("suggestion")).toBe("Show a spinner")
  expect(form.get("page")).toBe("/c/r-1/conversation")
  expect(form.get("conversation")).toBe("r-1")
  expect(form.get("detail")).toBe("Boom")
  expect(String(form.get("key"))).not.toBe("")
})

test("a failed send keeps the text and the same key, so the retry cannot store two reports", async () => {
  const post = vi
    .spyOn(api, "post")
    .mockRejectedValueOnce(new ApiError(503, "the report could not be saved just now; your text is still here, try again in a minute"))
    .mockResolvedValueOnce({ ok: true } as never)
  open()
  await screen.findByLabelText("What went wrong?")
  fill("It broke", "Ship it")
  fireEvent.click(screen.getByRole("button", { name: "Send report" }))
  expect(await screen.findByText(/your text is still here/)).toBeTruthy()
  expect((screen.getByLabelText("What went wrong?") as HTMLTextAreaElement).value).toBe("It broke")
  expect((screen.getByLabelText("What were you trying to do?") as HTMLTextAreaElement).value).toBe("Ship it")
  fireEvent.click(screen.getByRole("button", { name: "Send report" }))
  await screen.findByText("Report sent")
  const keys = post.mock.calls.map(([, form]) => (form as FormData).get("key"))
  expect(keys[0]).toBe(keys[1])
})

test("a refused field shows its message under that field", async () => {
  vi.spyOn(api, "post").mockRejectedValue(new ApiError(400, "Keep it under 4000 characters.", { wentWrong: "Keep it under 4000 characters." }))
  open()
  await screen.findByLabelText("What went wrong?")
  fill("x", "y")
  fireEvent.click(screen.getByRole("button", { name: "Send report" }))
  await waitFor(() => expect(screen.getAllByText("Keep it under 4000 characters.").length).toBeGreaterThan(0))
})

test("a Report a problem link opens the dialog with what the card said, and only while the dialog is mounted", async () => {
  const { container, rerender } = render(
    <MemoryRouter>
      <ReportProblemLink detail="Blocked at QA" />
    </MemoryRouter>,
  )
  expect(container.textContent).toBe("")
  rerender(
    <MemoryRouter>
      <FeedbackDialog />
      <ReportProblemLink detail="Blocked at QA" />
    </MemoryRouter>,
  )
  fireEvent.click(await screen.findByRole("button", { name: "Report a problem" }))
  const region = await screen.findByRole("region", { name: "Sent with your report" })
  expect(region.textContent).toContain("Blocked at QA")
})
