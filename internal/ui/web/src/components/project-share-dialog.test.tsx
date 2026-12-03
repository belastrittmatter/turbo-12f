import { act, fireEvent, render, screen, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import type { ProjectAccessPage, ProjectShareInviteResponse } from "@/api/types"
import { ProjectShareDialog } from "@/components/project-share-dialog"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv, viewerUser } from "@/lib/test-utils"

const originalClipboard = Object.getOwnPropertyDescriptor(navigator, "clipboard")

beforeEach(() => {
  setupShellTestEnv("2026-11-22T20:00:00Z")
  vi.useRealTimers()
  resetAppStore(operatorUser)
})

afterEach(() => {
  if (originalClipboard) {
    Object.defineProperty(navigator, "clipboard", originalClipboard)
  } else {
    delete (navigator as { clipboard?: unknown }).clipboard
  }
  teardownShellTestEnv()
})

const emptyAccessPage: ProjectAccessPage = {
  project: "bakery-blog",
  canManage: true,
  mail: false,
  members: [],
  knownUsers: ["dana@example.com"],
}

test("renders empty member state, invites without SMTP with copyable link, updates levels, and confirms removal", async () => {
  let state: ProjectAccessPage = {
    ...emptyAccessPage,
    members: [],
  }
  const onChanged = vi.fn()
  const writeText = vi.fn().mockResolvedValue(undefined)
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value: { writeText },
  })

  vi.spyOn(api, "get").mockImplementation(((path: string) => {
    if (path === "/api/p/bakery-blog/access") return Promise.resolve(state)
    if (path === "/api/projects") return Promise.resolve({ seen: ["bakery-blog"] })
    return Promise.reject(new Error(`unexpected GET ${path}`))
  }) as typeof api.get)

  const postSpy = vi.spyOn(api, "post").mockImplementation((async (path: string, form?: Record<string, string>) => {
    if (path === "/api/p/bakery-blog/access/invite") {
      if (form?.email === "bad") {
        throw new ApiError(400, `"bad" is not a valid email`)
      }
      state = {
        ...state,
        members: [{ email: form?.email ?? "", level: (form?.level as "pm" | "developer") ?? "developer" }],
      }
      const res: ProjectShareInviteResponse = {
        ok: true,
        notice: `Invited ${form?.email} to bakery-blog as ${form?.level}.`,
        email: form?.email ?? "",
        level: (form?.level as "pm" | "developer") ?? "developer",
        inviteLink: "http://t12.test/link?t=abc123",
      }
      return res
    }
    if (path === "/api/p/bakery-blog/access/level") {
      if (form?.level === "") {
        state = { ...state, members: [] }
      } else {
        state = {
          ...state,
          members: [{ email: form?.email ?? "", level: (form?.level as "pm" | "developer") ?? "developer" }],
        }
      }
      return { notice: "Updated." }
    }
    throw new Error(`unexpected POST ${path}`)
  }) as typeof api.post)

  render(
    <MemoryRouter>
      <ProjectShareDialog project="bakery-blog" open onOpenChange={vi.fn()} onChanged={onChanged} />
    </MemoryRouter>,
  )

  expect(await screen.findByText("No project members yet")).toBeTruthy()
  expect(screen.queryByText("Operators")).toBeNull()

  const emailInput = screen.getByLabelText("Email")
  fireEvent.change(emailInput, { target: { value: "bad" } })
  const form = emailInput.closest("form")
  expect(form).toBeTruthy()
  await act(async () => {
    fireEvent.submit(form!)
  })
  expect(await screen.findByText(/"bad" is not a valid email/)).toBeTruthy()

  fireEvent.change(emailInput, { target: { value: "alice@example.com" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Invite" }))
  })

  expect(postSpy).toHaveBeenCalledWith("/api/p/bakery-blog/access/invite", {
    email: "alice@example.com",
    level: "pm",
  })
  expect(await screen.findByDisplayValue("http://t12.test/link?t=abc123")).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: "Copy link" }))
  expect(writeText).toHaveBeenCalledWith("http://t12.test/link?t=abc123")
  expect(await screen.findByRole("button", { name: "Copied" })).toBeTruthy()
  expect(onChanged).toHaveBeenCalledTimes(1)

  fireEvent.click(screen.getByRole("button", { name: "Dismiss invite link" }))
  expect(screen.queryByDisplayValue("http://t12.test/link?t=abc123")).toBeNull()

  const roleTrigger = screen.getByRole("combobox", { name: "Role for alice@example.com" })
  await act(async () => {
    fireEvent.mouseDown(roleTrigger)
    fireEvent.click(roleTrigger)
  })
  const developer = await screen.findByRole("option", { name: /Developer/ })
  await act(async () => {
    fireEvent.pointerDown(developer, { pointerType: "mouse" })
    fireEvent.click(developer)
  })
  expect(postSpy).toHaveBeenCalledWith("/api/p/bakery-blog/access/level", {
    email: "alice@example.com",
    level: "developer",
  })

  fireEvent.click(screen.getByRole("button", { name: "Remove" }))
  const alertDialog = await screen.findByRole("alertdialog")
  expect(within(alertDialog).getByText("Remove alice@example.com?")).toBeTruthy()
  await act(async () => {
    fireEvent.click(within(alertDialog).getByRole("button", { name: "Remove member" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/p/bakery-blog/access/level", {
    email: "alice@example.com",
    level: "",
  })
  expect(await screen.findByText("No project members yet")).toBeTruthy()
})

test("omits invite link UI when SMTP is configured and reports clipboard unavailability cleanly", async () => {
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value: undefined,
  })
  let state: ProjectAccessPage = {
    ...emptyAccessPage,
    mail: true,
  }
  vi.spyOn(api, "get").mockImplementation(((path: string) => {
    if (path === "/api/p/bakery-blog/access") return Promise.resolve(state)
    if (path === "/api/projects") return Promise.resolve({ seen: ["bakery-blog"] })
    return Promise.reject(new Error(`unexpected GET ${path}`))
  }) as typeof api.get)

  const postSpy = vi.spyOn(api, "post").mockImplementation((async (path: string, form?: Record<string, string>) => {
    if (path === "/api/p/bakery-blog/access/invite") {
      state = { ...state, members: [{ email: form?.email ?? "", level: "pm" }] }
      return {
        ok: true,
        notice: `Invited ${form?.email}.`,
        email: form?.email ?? "",
        level: "pm",
      }
    }
    throw new Error(`unexpected POST ${path}`)
  }) as typeof api.post)

  render(
    <MemoryRouter>
      <ProjectShareDialog project="bakery-blog" open onOpenChange={vi.fn()} />
    </MemoryRouter>,
  )

  expect(await screen.findByText("Invite emails are sent automatically.")).toBeTruthy()
  fireEvent.change(screen.getByLabelText("Email"), { target: { value: "sam@example.com" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Invite" }))
  })
  expect(postSpy).toHaveBeenCalled()
  expect(screen.queryByLabelText("One-time invite link")).toBeNull()

  state = { ...state, mail: false }
  postSpy.mockImplementationOnce((async () => ({
    ok: true,
    notice: "Invited tina@example.com.",
    email: "tina@example.com",
    level: "pm",
    inviteLink: "http://t12.test/link?t=nocopy",
  })) as typeof api.post)
  fireEvent.change(screen.getByLabelText("Email"), { target: { value: "tina@example.com" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Invite" }))
  })
  expect(await screen.findByDisplayValue("http://t12.test/link?t=nocopy")).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: "Copy link" }))
  expect(await screen.findByText(/Clipboard access is unavailable/)).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Copied" })).toBeNull()
})

test("closes and navigates home when non-operator editor removes themselves", async () => {
  resetAppStore({ ...viewerUser, email: "ed@example.com" })
  const onOpenChange = vi.fn()
  const selfAccess: ProjectAccessPage = {
    project: "bakery-blog",
    canManage: true,
    mail: true,
      members: [{ email: "ed@example.com", level: "developer" }],
  }
  vi.spyOn(api, "get").mockImplementation(((path: string) => {
    if (path === "/api/p/bakery-blog/access") return Promise.resolve(selfAccess)
    if (path === "/api/projects") return Promise.resolve({ seen: [] })
    return Promise.reject(new Error(`unexpected GET ${path}`))
  }) as typeof api.get)
  vi.spyOn(api, "post").mockImplementation((() => Promise.resolve({ notice: "Removed ed@example.com from bakery-blog." })) as typeof api.post)

  render(
    <MemoryRouter initialEntries={["/p/bakery-blog"]}>
      <Routes>
        <Route path="/" element={<div data-testid="home-route">Home</div>} />
        <Route
          path="/p/:project"
          element={<ProjectShareDialog project="bakery-blog" open onOpenChange={onOpenChange} />}
        />
      </Routes>
    </MemoryRouter>,
  )

  fireEvent.click(await screen.findByRole("button", { name: "Remove" }))
  const alertDialog = await screen.findByRole("alertdialog")
  await act(async () => {
    fireEvent.click(within(alertDialog).getByRole("button", { name: "Remove member" }))
  })
  expect(onOpenChange).toHaveBeenCalledWith(false)
  expect(await screen.findByTestId("home-route")).toBeTruthy()
})

test("renders read-only view for viewers without mutation controls", async () => {
  resetAppStore(viewerUser)
  const viewerAccess: ProjectAccessPage = {
    project: "bakery-blog",
    canManage: false,
    mail: true,
      members: [
      { email: "viewer@example.com", level: "pm" },
      { email: "ed@example.com", level: "developer" },
    ],
  }
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(viewerAccess)) as typeof api.get)

  render(
    <MemoryRouter>
      <ProjectShareDialog project="bakery-blog" open onOpenChange={vi.fn()} />
    </MemoryRouter>,
  )

  expect(await screen.findByText("viewer@example.com")).toBeTruthy()
  expect(screen.getByText("ed@example.com")).toBeTruthy()
  expect(screen.queryByLabelText("Email")).toBeNull()
  expect(screen.queryByRole("button", { name: "Invite" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Remove" })).toBeNull()
  expect(screen.queryByRole("combobox", { name: /Role for/ })).toBeNull()
  expect(screen.queryByRole("link", { name: "Manage global roles" })).toBeNull()
})

test.each([
  { label: "desktop dialog", width: 1280, slot: "dialog-popup" },
  { label: "mobile sheet", width: 375, slot: "sheet-popup" },
])("renders cleanly in $label layout", async ({ width, slot }) => {
  vi.spyOn(window, "innerWidth", "get").mockReturnValue(width)
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(emptyAccessPage)) as typeof api.get)

  render(
    <MemoryRouter>
      <ProjectShareDialog project="bakery-blog" open onOpenChange={vi.fn()} />
    </MemoryRouter>,
  )

  expect(await screen.findByText("No project members yet")).toBeTruthy()
  expect(document.querySelector(`[data-slot="${slot}"]`)).toBeTruthy()
})

test("deduplicates members present in both inherited team members and direct project members", async () => {
  const mixedAccess: ProjectAccessPage = {
    project: "bakery-blog",
    team: { slug: "core", name: "Core Team" },
    canManage: true,
    mail: true,
    teamMembers: [
      { email: "alice@example.com", role: "pm" },
      { email: "bob@example.com", role: "developer" },
    ],
    members: [{ email: "Alice@Example.com", level: "developer" }],
  }
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(mixedAccess)) as typeof api.get)

  render(
    <MemoryRouter>
      <ProjectShareDialog project="bakery-blog" open onOpenChange={vi.fn()} />
    </MemoryRouter>,
  )

  expect(await screen.findByText("bob@example.com")).toBeTruthy()
  expect(screen.getAllByText(/alice@example\.com/i)).toHaveLength(1)
  expect(screen.getByText("Alice@Example.com")).toBeTruthy()
  expect(screen.getAllByText("1 member")).toHaveLength(2)
})

test("uses team.memberCount when all team members are already direct members and surfaces higher inherited team role", async () => {
  const allDirectAccess: ProjectAccessPage = {
    project: "bakery-blog",
    team: { slug: "core", name: "Core Team", memberCount: 1 },
    canManage: true,
    mail: true,
    teamMembers: [],
    members: [{ email: "alice@example.com", level: "pm", inheritedRole: "admin" }],
  }
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(allDirectAccess)) as typeof api.get)

  render(
    <MemoryRouter>
      <ProjectShareDialog project="bakery-blog" open onOpenChange={vi.fn()} />
    </MemoryRouter>,
  )

  expect(await screen.findByText("Every team member has a direct role below.")).toBeTruthy()
  expect(screen.getByText("Team: Admin")).toBeTruthy()
})
