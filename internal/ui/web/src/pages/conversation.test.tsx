import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { ConversationPage } from "@/api/types"
import { ConversationTab } from "@/pages/conversation"

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

const conversation: ConversationPage = {
  id: "r1",
  product: "shop",
  access: { editor: true, acceptor: true, run: true },
  detailed: false,
  title: "Add a basket",
  fullTitle: "Add a basket",
  now: "Talking it through",
  state: "Waiting its turn",
  busy: false,
  failed: "",
  messages: [{ from: "factory", text: "What should the basket hold?", turn: 1, writer: "", ts: 0 }],
  pending: false,
  gate: { open: false, reason: "Answer the question first." },
  canDecide: false,
  hasSuggestions: false,
  confirmed: "",
  plain: null,
  needsName: false,
  draft: null,
  job: "",
  working: false,
  paused: null,
  stopped: null,
  bound: false,
  building: false,
  preview: { running: false, url: "", other: "", failed: "" },
  lanes: [],
  recent: [],
  release: { state: "none", standing: "", reasons: [] },
  releaseActions: { canSignOff: false, canHold: false, canRelease: false },
}

function renderConversation(page: ConversationPage = conversation) {
  Element.prototype.scrollIntoView = () => undefined
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  vi.spyOn(URL, "createObjectURL").mockImplementation(() => "blob:conv-preview")
  vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => undefined)
  vi.spyOn(api, "get").mockImplementation(((path: string) => {
    if (path === "/api/approvals") {
      return Promise.resolve({ pending: [], recent: [] })
    }
    if (path.includes("/graph")) {
      return Promise.resolve({
        id: page.id,
        title: page.title,
        detailed: false,
        job: page.job,
        working: page.working,
        paused: page.paused,
        stopped: page.stopped,
        lastSeq: 0,
        active: false,
        pre: [],
        lanes: [],
        post: [],
      })
    }
    return Promise.resolve(page)
  }) as never)
  render(
    <MemoryRouter initialEntries={["/c/r1"]}>
      <Routes>
        <Route path="/c/:id" element={<ConversationTab />} />
      </Routes>
    </MemoryRouter>,
  )
}

test("the composer reserves room for the Observer bubble while the chat column is narrow", async () => {
  renderConversation(conversation)
  await act(async () => {})
  const send = await screen.findByRole("button", { name: "Send" })
  const footer = send.closest('[data-slot="chat-footer"]')
  expect(footer?.className.split(" ")).toEqual(expect.arrayContaining(["pb-18", "@min-[53rem]:pb-3"]))
  expect(footer?.parentElement?.closest(".\\@container")).toBeTruthy()
})

test("renders Decide for me only when canDecide is true and posts decide=1", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({} as never)
  renderConversation({
    ...conversation,
    gate: { open: true, reason: "still needed from the person: pages" },
    canDecide: true,
    hasSuggestions: true,
  })
  await act(async () => {})
  const decide = await screen.findByRole("button", { name: "Decide for me" })
  expect(screen.queryByRole("button", { name: "Accept suggestions" })).toBeNull()
  await act(async () => {
    fireEvent.click(decide)
  })
  expect(post).toHaveBeenCalledWith("/api/c/r1/answer", { text: "", decide: "1" })
})

test("renders Accept suggestions when only suggested non-delegable must-haves remain and posts yes", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({} as never)
  renderConversation({
    ...conversation,
    gate: { open: true, reason: "still needed from the person: users" },
    canDecide: false,
    hasSuggestions: true,
  })
  await act(async () => {})
  const accept = await screen.findByRole("button", { name: "Accept suggestions" })
  expect(screen.queryByRole("button", { name: "Decide for me" })).toBeNull()
  await act(async () => {
    fireEvent.click(accept)
  })
  expect(post).toHaveBeenCalledWith("/api/c/r1/answer", { text: "yes" })
})

test("hides Decide for me and shows a hint when human input is required without suggestions", async () => {
  renderConversation({
    ...conversation,
    gate: { open: true, reason: "still needed from the person: users" },
    canDecide: false,
    hasSuggestions: false,
  })
  await act(async () => {})
  await screen.findByRole("button", { name: "Send" })
  expect(screen.queryByRole("button", { name: "Decide for me" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Accept suggestions" })).toBeNull()
  expect(screen.getByText(/only you can decide what remains/i)).toBeTruthy()
})

test("omits Decide for me, Accept suggestions, and the missing-input hint when the plan is ready", async () => {
  renderConversation({
    ...conversation,
    gate: { open: false, reason: "" },
    plain: "The plan is ready.",
    canDecide: false,
    hasSuggestions: false,
  })
  await act(async () => {})
  await screen.findByRole("button", { name: "Send" })
  expect(screen.queryByRole("button", { name: "Decide for me" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Accept suggestions" })).toBeNull()
  expect(screen.queryByText(/only you can decide what remains/i)).toBeNull()
})

test("renders a clickable GitHub issue link in the request header and renders issue Markdown safely", async () => {
  const issueConv: ConversationPage = {
    ...conversation,
    source: {
      ref: "acme/shop#42",
      url: "https://github.com/acme/shop/issues/42",
      title: "Add wishlist",
      state: "closed",
      author: "alice",
    },
    messages: [
      {
        from: "person",
        turn: 1,
        writer: "You",
        ts: 1700000000,
        text: [
          "From GitHub issue [acme/shop#42](https://github.com/acme/shop/issues/42): Add wishlist",
          "",
          "| Field | Value |",
          "| --- | --- |",
          "| Item | Mug |",
          "",
          "- [x] Saved",
          "",
          "```ts",
          "const ok = true",
          "```",
          "",
          "<script>alert(1)</script>",
          "",
          "![shot](https://example.com/shot.png)",
        ].join("\n"),
      },
    ],
  }
  renderConversation(issueConv)
  await act(async () => {})
  const header = document.querySelector("header") as HTMLElement
  const headerLink = await within(header).findByRole("link", { name: /acme\/shop#42/i })
  expect(headerLink.getAttribute("href")).toBe("https://github.com/acme/shop/issues/42")
  expect(headerLink.textContent).toContain("closed")
  expect(screen.getByRole("table")).toBeTruthy()
  expect(screen.getByAltText("shot")).toBeTruthy()
  expect(document.querySelector("script")).toBeNull()
})

test("transcript renders attached image thumbnails with full-size preview modal and non-overflow styles", async () => {
  renderConversation({
    ...conversation,
    messages: [
      {
        from: "person",
        text: "",
        turn: 1,
        writer: "You",
        ts: 1700000000,
        images: [{ name: "wide-mockup.png", mimeType: "image/png", bytes: 4200, url: "/api/c/r1/images/0001-context-wide-mockup.png" }],
      },
      ...conversation.messages,
    ],
  })
  await act(async () => {})
  const thumb = await screen.findByAltText("wide-mockup.png")
  expect(thumb.getAttribute("src")).toBe("/api/c/r1/images/0001-context-wide-mockup.png")
  expect(thumb.className).toContain("max-w-full")
  expect(thumb.className).toContain("object-contain")

  fireEvent.click(screen.getByRole("button", { name: "View wide-mockup.png full size" }))
  expect(await screen.findByRole("dialog")).toBeTruthy()
})

test("composer supports paste, image-only send, text preservation on failure, and blocks paste while busy", async () => {
  const postSpy = vi.spyOn(api, "post").mockRejectedValueOnce(new Error("boom")).mockResolvedValueOnce({ ok: true } as never)
  renderConversation(conversation)
  await act(async () => {})

  const textarea = (await screen.findByPlaceholderText("Your answer")) as HTMLTextAreaElement
  const send = screen.getByRole("button", { name: "Send" }) as HTMLButtonElement
  expect(send.disabled).toBe(true)

  const clip = new File([new Uint8Array([9, 8])], "paste.png", { type: "image/png" })
  fireEvent.paste(textarea, {
    clipboardData: {
      items: [{ kind: "file", type: "image/png", getAsFile: () => clip }],
      files: [clip],
    },
  })
  expect(await screen.findByRole("button", { name: "Remove paste.png" })).toBeTruthy()
  expect(send.disabled).toBe(false)

  fireEvent.change(textarea, { target: { value: "Match these spacing tokens" } })
  fireEvent.click(send)
  await act(async () => {})
  expect(postSpy).toHaveBeenCalledTimes(1)
  expect(textarea.value).toBe("Match these spacing tokens")

  fireEvent.change(textarea, { target: { value: "" } })
  fireEvent.click(send)
  fireEvent.click(send)
  await act(async () => {})
  expect(postSpy).toHaveBeenCalledTimes(2)
  expect(postSpy.mock.calls[1]?.[1]).toBeInstanceOf(FormData)
})

test("pasting image while turn is busy does not attach", async () => {
  renderConversation({ ...conversation, busy: true, job: "ask" })
  await act(async () => {})
  const textarea = await screen.findByPlaceholderText(/The factory is working/i)
  const clip = new File([new Uint8Array([9, 8])], "late.png", { type: "image/png" })
  fireEvent.paste(textarea, {
    clipboardData: {
      items: [{ kind: "file", type: "image/png", getAsFile: () => clip }],
      files: [clip],
    },
  })
  expect(screen.queryByRole("button", { name: "Remove late.png" })).toBeNull()
})

test("allows editors to update and clear attached issues before confirmation, and hides editor once confirmed", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({
    ...conversation,
    repository: { slug: "acme/shop", url: "https://github.com/acme/shop" },
    sources: [{ ref: "acme/shop#42", url: "https://github.com/acme/shop/issues/42", title: "Original issue" }],
    maxIssues: 5,
  })
  await act(async () => {})

  fireEvent.click(await screen.findByRole("button", { name: "Add attachment" }))
  fireEvent.click(await screen.findByRole("menuitem", { name: /Edit issues \(1\/5\)/ }))
  const issueInput = screen.getByLabelText("Attached GitHub issues")
  fireEvent.change(issueInput, { target: { value: "#43" } })
  fireEvent.click(screen.getByRole("button", { name: "Add issue" }))
  fireEvent.change(screen.getByLabelText(/Note for the Context creator/i), { target: { value: "Include checkout fix" } })

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save issues" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/issues", {
    issue: ["acme/shop#42", "acme/shop#43"],
    note: "Include checkout fix",
  })

  postSpy.mockClear()
  fireEvent.click(await screen.findByRole("button", { name: "Add attachment" }))
  fireEvent.click(await screen.findByRole("menuitem", { name: /Edit issues/ }))
  fireEvent.click(screen.getByRole("button", { name: "Remove acme/shop#42" }))
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save issues" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/issues", {})

  cleanup()
  renderConversation({
    ...conversation,
    confirmed: "alice@example.com",
    sources: [{ ref: "acme/shop#42" }],
  })
  await act(async () => {})
  expect(screen.queryByRole("button", { name: "Add attachment" })).toBeNull()
})

test("renders inline plan and posts autostart=1 when confirming and starting build", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({
    ...conversation,
    plain: "## Summary\n\nBuild the basket page.",
    messages: [
      {
        from: "factory",
        text: "Everything is clear.\n\nThe plan is ready. Read it in plain words in /tmp/home/plain.md. If it is right, confirm it and we start.",
        turn: 1,
        writer: "The factory",
        ts: 0,
      },
    ],
  })
  await act(async () => {})

  expect(screen.queryByText(/\/tmp\/home\/plain\.md/)).toBeNull()
  expect(await screen.findByText("The plan in plain words")).toBeTruthy()
  expect(screen.getByText("Build the basket page.")).toBeTruthy()

  const btn = screen.getByRole("button", { name: "Confirm & start build" })
  await act(async () => {
    fireEvent.click(btn)
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/confirm", { autostart: "1" })
})

test("renders confirmed workspace with inline build, preview, release controls, and collapsible plan", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({
    ...conversation,
    confirmed: "alice@example.com",
    confirmedPlain: "## Summary\n\nConfirmed basket plan.",
    bound: true,
    now: "Everything you asked for is ready to try on the test site.",
    state: "Ready to try on the test site",
    lanes: [{ lane: "t1", title: "Basket UI", state: "Ready to try on the test site", reason: "", resumable: false, cells: [] }],
    release: { state: "green", standing: "ready", reasons: [] },
    releaseActions: { canSignOff: true, canHold: true, canRelease: false },
  })
  await act(async () => {})

  expect(await screen.findByRole("button", { name: "Continue build" })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Open preview" })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Sign off" })).toBeTruthy()
  expect(screen.getByText("Basket UI")).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: /Confirmed plan/i }))
  expect(await screen.findByText("Confirmed basket plan.")).toBeTruthy()

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Sign off" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/signoff", {})
})

test("renders session visual snapshots and routes production release to product level", async () => {
  renderConversation({
    ...conversation,
    confirmed: "alice@example.com",
    bound: true,
    release: { state: "green", standing: "signed off", reasons: [] },
    releaseActions: { canSignOff: false, canHold: true, canRelease: true },
    pairs: [
      {
        what: "Home screen at 1280x720",
        before: "before.png",
        after: "after.png",
        predicted: true,
        screen: "Home screen",
        width: 1280,
        height: 720,
      },
    ],
  })
  await act(async () => {})

  expect(await screen.findByText("Session visual snapshots (1)")).toBeTruthy()
  expect(screen.getByRole("button", { name: "Inspect snapshot: Home screen at 1280x720" })).toBeTruthy()
  const manageLink = screen.getByText(/Manage release on shop/i).closest("a")
  expect(manageLink?.getAttribute("href")).toBe("/p/shop#product-release")
})

test("renders live step activity lines while setup or devops is running and actionable error guidance on failure", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({
    ...conversation,
    busy: true,
    activity: {
      action: "confirm",
      label: "Setting up project & running checks",
      detail: "running unit (npm test)",
      startedAt: Math.floor(Date.now() / 1000) - 10,
      lines: ["setup: checking product repository...", "project-gate: running unit (npm test)..."],
    },
  })
  await act(async () => {})

  expect(await screen.findByText("Setting up project & running checks")).toBeTruthy()
  expect(screen.queryByText("project-gate: running unit (npm test)...")).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Show details" }))
  expect(screen.getByText("project-gate: running unit (npm test)...")).toBeTruthy()

  cleanup()
  renderConversation({
    ...conversation,
    plain: "Ready plan",
    failed: "project gate did not pass (unit): unit exited 1",
  })
  await act(async () => {})

  expect(await screen.findByText("Project setup or base checks failed")).toBeTruthy()
  expect(screen.getByText("What to do next")).toBeTruthy()
  expect(screen.getByText("Technical details")).toBeTruthy()

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Retry confirm & setup" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/confirm", { autostart: "1" })
})

test("posts one repository name when the form submits twice before the response", async () => {
  const response = Promise.withResolvers<{ ok: boolean }>()
  const post = vi.spyOn(api, "post").mockReturnValueOnce(response.promise)
  renderConversation({ ...conversation, product: "", suggestedRepoName: "bakery-orders" })

  const button = await screen.findByRole("button", { name: "Confirm repo name" })
  const form = button.closest("form")
  if (!form) throw new Error("Missing repository name form")
  act(() => {
    fireEvent.submit(form)
    fireEvent.submit(form)
  })

  expect(post).toHaveBeenCalledTimes(1)
  expect(button.hasAttribute("disabled")).toBe(true)
  expect(button.getAttribute("aria-busy")).toBe("true")
  await act(async () => response.resolve({ ok: true }))
})

test("renders local draft repo confirmation, one-by-one interactive question widget, and Mock UI Studio with Advance mode", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({
    ...conversation,
    product: "",
    suggestedRepoName: "bakery-orders",
    repoConfirmed: false,
    githubOwner: "huyhuyhuy8s",
    needsName: true,
    mustHaves: [
      { key: "goal", label: "Goal", given: true, summary: "Bakery orders" },
      { key: "users", label: "Users", given: false },
    ],
    questions: [
      {
        must_have: "users",
        text: "Who will use the ordering site?",
        kind: "single_choice",
        recommended: "Local customers & bakery staff",
        options: [
          { label: "Customers & bakery staff", value: "Local customers place orders and bakery staff manage fulfillment", recommended: true },
          { label: "Wholesale buyers only", value: "Registered bakery wholesale clients" },
        ],
      },
    ],
  })

  expect(await screen.findByText("Local draft project")).toBeTruthy()
  const repoInput = screen.getByLabelText(/Suggested GitHub repository name/) as HTMLInputElement
  expect(repoInput.value).toBe("bakery-orders")
  fireEvent.change(repoInput, { target: { value: "fresh-bakery" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Confirm repo name" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/repo-name", { name: "fresh-bakery" })

  expect(screen.getByText("Who will use the ordering site?")).toBeTruthy()
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: /Customers & bakery staff/ }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/answer", {
    text: "Local customers place orders and bakery staff manage fulfillment",
  })

  cleanup()
  postSpy.mockClear()
  renderConversation({
    ...conversation,
    plain: "Build fresh-bakery with Home and Cart.",
    mockUI: {
      title: "Fresh Bakery",
      summary: "Daily sourdough orders",
      productType: "web-app",
      screens: [
        {
          id: "home",
          name: "Home",
          capability: "storefront",
          requirements: ["SHOP-REQ-001: Daily specials grid"],
          scenarios: [{ id: "SHOP-SC-002", name: "Sold out badge shown", error: true, then: ["Out-of-stock message appears"] }],
        },
      ],
      approved: false,
    },
  })

  expect(await screen.findByText("Interactive Mock UI")).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Confirm & start build" })).toBeNull()

  fireEvent.click(screen.getByRole("switch", { name: "Advance mode" }))
  fireEvent.click(screen.getByRole("button", { name: "Wireframe" }))
  expect(await screen.findByText(/SECTION: HERO/)).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: "Error" }))
  expect(screen.getByText("Sold out badge shown")).toBeTruthy()

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Approve Mock UI" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/mock-ui/approve", expect.objectContaining({ tokens: expect.any(String) }))
})

test("renders GitHubProjectCard after plan confirmation and creates follow-up GitHub issues", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({
    ...conversation,
    confirmed: "lan@example.com",
    bound: true,
    githubProject: {
      repo: "huyhuyhuy8s/fresh-bakery",
      url: "https://github.com/huyhuyhuy8s/fresh-bakery",
      issues: [
        {
          number: 1,
          ref: "huyhuyhuy8s/fresh-bakery#1",
          title: "[Plan] Fresh Bakery",
          url: "https://github.com/huyhuyhuy8s/fresh-bakery/issues/1",
          state: "open",
          kind: "plan",
        },
      ],
    },
  })

  expect(await screen.findByText("GitHub Repository & Issues")).toBeTruthy()
  expect(screen.getByText("[Plan] Fresh Bakery")).toBeTruthy()

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Re-sync plan" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/github/sync", {})

  fireEvent.click(screen.getByRole("button", { name: "New issue" }))
  fireEvent.change(screen.getByLabelText("Issue title"), { target: { value: "Add loyalty points" } })
  fireEvent.change(screen.getByLabelText("Details (optional)"), { target: { value: "Track points per order" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Create GitHub issue" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/github/issues", {
    title: "Add loyalty points",
    body: "Track points per order",
  })
})

test("strips duplicate question wall from factory bubble and supports pick best default", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({
    ...conversation,
    messages: [
      { from: "person", writer: "Lan", turn: 1, ts: 1700000000, text: "Build a bakery shop" },
      {
        from: "factory",
        writer: "The factory",
        turn: 1,
        ts: 1700000010,
        text: "Got it, a bakery shop!\n\nTo start, I still need:\n1. What is the main journey?",
      },
    ],
    mustHaves: [
      { key: "goal", label: "Goal", given: true, summary: "Bakery shop" },
      { key: "core_journey", label: "Core journey", given: false },
    ],
    questions: [
      {
        must_have: "core_journey",
        text: "What is the main journey a shopper completes?",
        kind: "single_choice",
        recommended: "Browse and order bread",
        options: [
          { label: "Browse & order", value: "Browse and order bread", recommended: true },
          { label: "Reserve pickup slot", value: "Book a morning pickup slot" },
        ],
      },
    ],
  })

  expect(await screen.findByText("Got it, a bakery shop!")).toBeTruthy()
  expect(screen.queryByText(/To start, I still need:/)).toBeNull()
  expect(screen.getAllByText("Core journey").length).toBeGreaterThan(0)
  expect(screen.queryByText("core_journey")).toBeNull()

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Not sure — pick best default" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/answer", { text: "Browse and order bread" })
})

test("renders early clickable mockup before plan is ready and supports live interactive flow", async () => {
  vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({
    ...conversation,
    questions: [
      {
        must_have: "look",
        text: "Which look fits best?",
        kind: "style_palette",
        recommended: "Warm cream & espresso",
      },
    ],
    mockUI: {
      title: "Fresh Bakery",
      summary: "Daily bread and pastries",
      productType: "web-app",
      screens: [
        {
          id: "home",
          name: "Home",
          capability: "storefront",
          requirements: ["SHOP-REQ-001: Daily specials"],
          scenarios: [{ id: "SHOP-SC-001", name: "Add pastry", given: ["Home is open"], when: ["Click add"], then: ["Item appears"] }],
        },
        {
          id: "menu",
          name: "Menu",
          description: "Full bread catalogue",
        },
      ],
      approved: false,
    },
  })

  const openBtn = await screen.findByRole("button", { name: "Open clickable preview" })
  fireEvent.click(openBtn)
  expect(await screen.findByText("Early clickable preview")).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: "Try flow" }))
  fireEvent.change(screen.getByPlaceholderText("Try adding a sample item on Home…"), {
    target: { value: "Sourdough Loaf" },
  })
  fireEvent.click(screen.getByRole("button", { name: "Run action" }))
  expect(await screen.findByText("Sourdough Loaf")).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: /Next: Menu/ }))
  expect((await screen.findAllByText("Full bread catalogue")).length).toBeGreaterThan(0)
})
