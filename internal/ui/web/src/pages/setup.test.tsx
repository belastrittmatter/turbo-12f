import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { MemoryRouter } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { SetupStatus } from "@/api/types"
import { resetAppStore } from "@/lib/store"
import { operatorUser, viewerUser } from "@/lib/test-utils"
import { ConnectionsPageView } from "@/pages/setup"

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.restoreAllMocks()
  resetAppStore()
})

const emptySetup: SetupStatus = {
  envFile: "/home/op/.config/t12/env",
  needsSetup: true,
  github: { installed: true, connected: false },
  agy: { installed: true, connected: false, mode: "none", oauthPresent: false, apiKeySet: false },
  omp: { installed: true, connected: false, profile: "t12-worker", authPresent: false },
  claude: { claudeInstalled: true, ompInstalled: true, connected: false, mode: "none", oauthPresent: false, ompPresent: false, apiKeySet: false },
}

test("ConnectionsPageView enforces Operator access", () => {
  resetAppStore(viewerUser)
  render(
    <MemoryRouter>
      <ConnectionsPageView />
    </MemoryRouter>,
  )
  expect(screen.getByText("Operator access required")).toBeTruthy()
})

test("ConnectionsPageView displays zero state, polls GitHub device code to connected, saves masked API keys, and switches modes", async () => {
  resetAppStore(operatorUser)
  let current: SetupStatus = structuredClone(emptySetup)
  let getCount = 0

  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path !== "/api/setup/status") throw new Error("unexpected " + path)
    getCount++
    if (getCount >= 2 && current.github.flow?.state === "pending") {
      current = {
        ...current,
        github: {
          installed: true,
          connected: true,
          login: "lan-dev",
          repoCount: 14,
          flow: { provider: "github", state: "succeeded" },
        },
      }
    }
    return current as never
  })

  const postSpy = vi.spyOn(api, "post").mockImplementation(async (path: string, form?: unknown) => {
    const f = (form ?? {}) as Record<string, string>
    if (path === "/api/setup/github/start") {
      current = {
        ...current,
        github: {
          ...current.github,
          flow: {
            provider: "github",
            state: "pending",
            userCode: "WXYZ-1234",
            verificationUrl: "https://github.com/login/device",
            message: "Copy code",
          },
        },
      }
      return { ok: true, status: current } as never
    }
    if (path === "/api/setup/agy/apikey") {
      current = {
        ...current,
        agy: {
          installed: true,
          connected: true,
          mode: "api_key",
          oauthPresent: false,
          apiKeySet: true,
          apiKeyMask: "••••9876",
          modelProvider: "gemini",
        },
      }
      expect(f.apiKey).toBe("AIzaSecret9876")
      return { ok: true, status: current, notice: "Gemini API key saved." } as never
    }
    if (path === "/api/setup/agy/mode") {
      current = {
        ...current,
        agy: {
          installed: true,
          connected: false,
          mode: "none",
          oauthPresent: false,
          apiKeySet: false,
        },
      }
      return { ok: true, status: current, notice: "Switched to OAuth." } as never
    }
    if (path === "/api/setup/claude/apikey") {
      current = {
        ...current,
        claude: {
          ...current.claude,
          connected: true,
          mode: "api_key",
          apiKeySet: true,
          apiKeyMask: "••••4321",
        },
      }
      return { ok: true, status: current } as never
    }
    if (path === "/api/setup/omp/profile") {
      current = {
        ...current,
        omp: { ...current.omp, profile: f.profile || "t12-worker" },
      }
      return { ok: true, status: current } as never
    }
    if (path === "/api/setup/omp/login/start") {
      current = {
        ...current,
        omp: {
          ...current.omp,
          flow: {
            provider: "omp",
            state: "pending",
            command: current.omp.profile === "default" ? "omp" : `omp --profile ${current.omp.profile}`,
            message: "Run omp and type /login.",
          },
        },
      }
      return { ok: true, status: current } as never
    }
    if (path === "/api/setup/test") {
      return { result: { provider: f.provider, ok: false, error: "Provider check failed with [REDACTED]" }, status: current } as never
    }
    return { ok: true, status: current } as never
  })

  render(
    <MemoryRouter>
      <ConnectionsPageView />
    </MemoryRouter>,
  )

  expect(await screen.findByText(/GitHub unlocks repository-backed projects/)).toBeTruthy()
  expect(screen.getByText("Finish setup to unlock the factory")).toBeTruthy()
  expect(screen.getAllByRole("listitem")).toHaveLength(4)
  for (const name of ["GitHub", "agy", "omp", "Claude Code"]) {
    expect(screen.getByRole("group", { name })).toBeTruthy()
  }
  expect(screen.getAllByText("Not connected")).toHaveLength(4)

  const openOptions = async (name: string) => {
    fireEvent.click(screen.getByRole("button", { name: `More options for ${name}` }))
    return await screen.findByRole("dialog")
  }
  const closeOptions = async (dialog: HTMLElement) => {
    fireEvent.click(within(dialog).getByRole("button", { name: "Done" }))
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
  }

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Sign in with GitHub" }))
  })
  expect(await screen.findByText("WXYZ-1234")).toBeTruthy()
  expect(screen.getByRole("link", { name: /Open verification page/ })).toBeTruthy()

  const github = screen.getByRole("group", { name: "GitHub" })
  await waitFor(() => expect(within(github).getByText("@lan-dev")).toBeTruthy(), { timeout: 4000 })
  expect(within(github).getByText("14")).toBeTruthy()
  expect(within(github).getByText("Connected")).toBeTruthy()

  const agyDialog = await openOptions("agy")
  fireEvent.click(within(agyDialog).getByRole("button", { name: "Gemini API key" }))
  const agyInput = await within(agyDialog).findByLabelText("Gemini API key")
  fireEvent.change(agyInput, { target: { value: "AIzaSecret9876" } })
  await act(async () => {
    fireEvent.click(within(agyDialog).getByRole("button", { name: "Save API key" }))
  })
  expect(await within(agyDialog).findByText("••••9876")).toBeTruthy()
  expect((within(agyDialog).getByLabelText("Gemini API key") as HTMLInputElement).value).toBe("")

  fireEvent.click(within(agyDialog).getByRole("button", { name: "Google OAuth" }))
  await act(async () => {
    fireEvent.click(within(agyDialog).getByRole("button", { name: "Switch to Google OAuth" }))
  })
  expect(current.agy.apiKeySet).toBe(false)

  await act(async () => {
    fireEvent.click(within(agyDialog).getByRole("button", { name: "Run agy connection test" }))
  })
  expect(await within(agyDialog).findByText("Provider check failed with [REDACTED]")).toBeTruthy()
  expect(postSpy).toHaveBeenCalledWith("/api/setup/test", { provider: "agy" })
  await closeOptions(agyDialog)
  expect(within(screen.getByRole("group", { name: "agy" })).getByText("Needs attention")).toBeTruthy()

  const claudeDialog = await openOptions("Claude Code")
  fireEvent.click(within(claudeDialog).getByRole("button", { name: "Anthropic API key" }))
  const claudeInput = await within(claudeDialog).findByLabelText("Anthropic API key")
  fireEvent.change(claudeInput, { target: { value: "sk-ant-test-4321" } })
  await act(async () => {
    fireEvent.click(within(claudeDialog).getByRole("button", { name: "Save API key" }))
  })
  expect(await within(claudeDialog).findByText("••••4321")).toBeTruthy()
  expect(postSpy).toHaveBeenCalledWith("/api/setup/claude/apikey", { apiKey: "sk-ant-test-4321" })
  await closeOptions(claudeDialog)

  const ompDialog = await openOptions("omp")
  await act(async () => {
    fireEvent.click(within(ompDialog).getByRole("button", { name: "default" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/setup/omp/profile", { profile: "default" })
  await closeOptions(ompDialog)

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Connect omp" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/setup/omp/login/start", {})
  expect(await screen.findByText(/Run omp and type \/login/)).toBeTruthy()
  expect(screen.getByRole("button", { name: "Finish sign-in" })).toBeTruthy()

  const ompPending = await openOptions("omp")
  await act(async () => {
    fireEvent.click(within(ompPending).getByRole("button", { name: "Run omp connection test" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/setup/test", { provider: "omp" })
})

test("ConnectionsPageView renders dedicated cloud setup dashboard when cloud mode is enabled", async () => {
  resetAppStore(operatorUser)
  const cloudSetup: SetupStatus = {
    envFile: "Vercel + GitHub Actions Environment",
    needsSetup: false,
    cloud: {
      enabled: true,
      stateRepo: "huyhuyhuy8s/turbo-12f-state",
      stateBranch: "main",
      workflowRepo: "huyhuyhuy8s/turbo-12f",
      workflowFile: "t12-worker.yml",
      githubOwner: "huyhuyhuy8s",
      askMode: "worker",
      agyOAuth: true,
      workerReady: true,
    },
    github: { installed: true, connected: true, login: "huyhuyhuy8s", repoCount: 12 },
    agy: { installed: true, connected: true, mode: "oauth", oauthPresent: true, apiKeySet: false },
    omp: { installed: true, connected: false, profile: "cloud", authPresent: false },
    claude: { claudeInstalled: true, ompInstalled: true, connected: false, mode: "none", oauthPresent: false, ompPresent: false, apiKeySet: false },
  }
  vi.spyOn(api, "get").mockResolvedValue(cloudSetup as never)
  const postSpy = vi.spyOn(api, "post").mockImplementation(async (_path: string, form?: unknown) => {
    const f = (form ?? {}) as Record<string, string>
    if (f.provider === "agy") {
      return {
        result: { provider: "agy", ok: true, message: "agy Google OAuth worker mode is active." },
        status: cloudSetup,
      } as never
    }
    return {
      result: { provider: f.provider || "github", ok: true, message: "Connected as @huyhuyhuy8s with access to SSoT huyhuyhuy8s/turbo-12f-state." },
      status: cloudSetup,
    } as never
  })

  render(
    <MemoryRouter>
      <ConnectionsPageView />
    </MemoryRouter>,
  )

  expect(await screen.findByText("GitHub & state")).toBeTruthy()
  expect(screen.getByText(/Cloud factory ready/i)).toBeTruthy()
  expect(screen.getAllByRole("listitem")).toHaveLength(4)
  for (const name of ["GitHub & state", "Cloud worker", "agy", "Claude"]) {
    expect(screen.getByRole("group", { name })).toBeTruthy()
  }
  expect(screen.queryByRole("button", { name: "Sign in with GitHub" })).toBeNull()

  fireEvent.click(screen.getByRole("button", { name: "More options for agy" }))
  const agyDialog = await screen.findByRole("dialog")
  expect(within(agyDialog).getByText("./scripts/cloud-setup.sh --agy-oauth huyhuyhuy8s")).toBeTruthy()
  expect(within(agyDialog).getByText(/cannot change these settings/)).toBeTruthy()
  fireEvent.click(within(agyDialog).getByRole("button", { name: "Done" }))
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())

  fireEvent.click(screen.getByRole("button", { name: "View checklist" }))
  const workerDialog = await screen.findByRole("dialog")
  expect(within(workerDialog).getByText(/SSoT State Repo/)).toBeTruthy()
  fireEvent.click(within(workerDialog).getByRole("button", { name: "Done" }))
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Test all connections" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/setup/test", { provider: "github" })
  expect(postSpy).toHaveBeenCalledWith("/api/setup/test", { provider: "agy" })

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Test github connection" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/setup/test", { provider: "github" })
  expect(await screen.findByText(/Connected as @huyhuyhuy8s/)).toBeTruthy()
})
