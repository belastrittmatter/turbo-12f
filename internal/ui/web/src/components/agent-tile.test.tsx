import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { MemoryRouter } from "react-router"
import { AgentPicker, AgentTile, type Agent } from "@/components/agent-tile"
import type { Page } from "@/lib/use-page"

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const initialAgent: Agent = {
  harness: "agy",
  model: "gemini-4-neon",
  thinking: "medium",
  set: true,
  error: "",
  harnesses: ["agy", "omp"],
  models: { agy: ["gemini-4-neon", "gemini-4-hydrogen"], omp: ["anthropic/claude-sonnet-5-5"] },
  thinkingLevels: {
    agy: ["low", "medium", "high", "xhigh"],
    omp: ["off", "minimal", "low", "medium", "high", "xhigh", "max"],
  },
}

function pageOf(data: Agent): Page<Agent> {
  return { data, error: null, loading: false, refetch: () => {} }
}

test("AgentTile lets an operator update model and reasoning level", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ harness: "agy", model: "gemini-4-hydrogen", thinking: "high" })

  render(<AgentTile operator page={pageOf(initialAgent)} />)

  fireEvent.change(screen.getByLabelText("Model"), { target: { value: "gemini-4-hydrogen" } })
  const reasoning = screen.getByRole("combobox", { name: "Reasoning" })
  await act(async () => {
    fireEvent.mouseDown(reasoning)
    fireEvent.click(reasoning)
  })
  expect(screen.queryByRole("option", { name: "Max" })).toBeNull()
  expect(screen.queryByRole("option", { name: "Off" })).toBeNull()
  expect(screen.queryByRole("option", { name: "Minimal" })).toBeNull()
  const highOption = await screen.findByRole("option", { name: "High" })
  await act(async () => {
    fireEvent.pointerDown(highOption, { pointerType: "mouse" })
    fireEvent.click(highOption)
  })

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
  })

  expect(postSpy).toHaveBeenCalledWith("/api/agent", {
    harness: "agy",
    model: "gemini-4-hydrogen",
    thinking: "high",
  })
})

test("AgentTile resets reasoning to Harness default when switching from agy to omp", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ harness: "omp", model: "anthropic/claude-sonnet-5-5", thinking: "" })

  render(<AgentTile operator page={pageOf(initialAgent)} />)

  const harness = screen.getByRole("combobox", { name: "Harness" })
  await act(async () => {
    fireEvent.mouseDown(harness)
    fireEvent.click(harness)
  })
  const ompOption = await screen.findByRole("option", { name: "Omp" })
  await act(async () => {
    fireEvent.pointerDown(ompOption, { pointerType: "mouse" })
    fireEvent.click(ompOption)
  })

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
  })

  expect(postSpy).toHaveBeenCalledWith("/api/agent", {
    harness: "omp",
    model: "anthropic/claude-sonnet-5-5",
    thinking: "",
  })
})

test("AgentTile renders non-operator summary with separate model and reasoning", () => {
  render(<AgentTile operator={false} page={pageOf(initialAgent)} />)
  expect(screen.getByText(/gemini-4-neon/)).toBeTruthy()
  expect(screen.getByText(/Medium reasoning/)).toBeTruthy()
})

test("AgentTile lists unconnected harnesses/models and unsupported reasoning as disabled until connected", async () => {
  const mixedAgent: Agent = {
    harness: "agy",
    model: "gemini-4-neon",
    thinking: "medium",
    set: true,
    error: "",
    harnesses: ["agy", "omp"],
    models: {
      agy: ["gemini-4-neon"],
      omp: ["anthropic/claude-sonnet-5-5"],
    },
    thinkingLevels: {
      agy: ["low", "medium", "high", "xhigh"],
      omp: ["off", "minimal", "low", "medium", "high", "xhigh", "max"],
    },
    availability: {
      agy: { connected: true, installed: true },
      omp: { connected: false, installed: true, reason: "Sign in via omp or connect in Connections" },
    },
  }

  render(<AgentTile operator page={pageOf(mixedAgent)} />)

  const harness = screen.getByRole("combobox", { name: "Harness" })
  await act(async () => {
    fireEvent.mouseDown(harness)
    fireEvent.click(harness)
  })
  const ompOpt = await screen.findByRole("option", { name: /Omp.*Not connected/i })
  expect(ompOpt.getAttribute("aria-disabled")).toBe("true")
  expect(screen.queryByRole("option", { name: /Claude/i })).toBeNull()

  const reasoning = screen.getByRole("combobox", { name: "Reasoning" })
  await act(async () => {
    fireEvent.mouseDown(reasoning)
    fireEvent.click(reasoning)
  })
  const maxOpt = await screen.findByRole("option", { name: /Max/i })
  expect(maxOpt.getAttribute("aria-disabled")).toBe("true")
})

function renderPicker(agent: Agent, operator = true) {
  render(
    <MemoryRouter>
      <AgentPicker operator={operator} agent={agent} value={null} onChange={() => {}} />
    </MemoryRouter>,
  )
}

const ompOnly: Agent = {
  ...initialAgent,
  harness: "omp",
  model: "anthropic/claude-sonnet-5-5",
  thinking: "",
  availability: {
    agy: { connected: false, installed: true, reason: "Connect agy under Your connections." },
    omp: { connected: true, installed: true },
  },
}

test("the composer picker offers only the harnesses the person connected and links the rest to Connections", async () => {
  renderPicker(ompOnly)
  fireEvent.click(screen.getByRole("button", { name: /Agent:/ }))
  const group = await screen.findByRole("group", { name: "Harness" })
  expect(group.querySelector("button")?.textContent).toBe("Omp")
  expect(group.querySelectorAll("button")).toHaveLength(1)
  const connect = screen.getByRole("link", { name: "Connect Agy" })
  expect(connect.getAttribute("href")).toBe("/connections")
  expect(connect.className).toContain("text-warning")
  expect(screen.queryByText(/Gemini 4 Hydrogen/)).toBeNull()
  expect(screen.queryByText(/Unavailable/)).toBeNull()
})

test("the composer picker with nothing connected shows only amber Connect links", () => {
  renderPicker({ ...initialAgent, availability: { agy: { connected: false, installed: true }, omp: { connected: false, installed: true } } })
  expect(screen.queryByRole("button", { name: /Agent:/ })).toBeNull()
  expect(screen.getByRole("link", { name: "Connect Agy" }).getAttribute("href")).toBe("/connections")
  expect(screen.getByRole("link", { name: "Connect Omp" }).getAttribute("href")).toBe("/connections")
  expect(screen.queryByText(/Gemini 4/)).toBeNull()
})

test("a person who is not an Operator sees a Connect link, not the default harness they have not connected", () => {
  renderPicker({ ...initialAgent, availability: { agy: { connected: false, installed: true }, omp: { connected: true, installed: true } } }, false)
  expect(screen.getByRole("link", { name: "Connect Agy" })).toBeTruthy()
  expect(screen.queryByText(/Gemini 4 Neon/)).toBeNull()
})

test("a connected default keeps the plain summary for a non-Operator", () => {
  renderPicker({ ...initialAgent, availability: { agy: { connected: true, installed: true }, omp: { connected: false, installed: true } } }, false)
  expect(screen.getByLabelText(/Agent: Agy · Gemini 4 Neon/)).toBeTruthy()
  expect(screen.queryByRole("link")).toBeNull()
})
