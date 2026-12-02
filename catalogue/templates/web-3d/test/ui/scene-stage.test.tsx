import { act, cleanup, render, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import type { ReactNode } from "react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { SceneStage } from "@/client/components/three/SceneStage"

// jsdom has no WebGL. The mock stands in for the canvas and records what the stage asks of it.
const canvasProps = vi.hoisted(() => ({ last: {} as Record<string, unknown> }))
vi.mock("@react-three/fiber", () => ({
  Canvas: (props: { children?: ReactNode } & Record<string, unknown>) => {
    canvasProps.last = props
    return <canvas data-testid="canvas" />
  },
  useFrame: () => undefined,
}))

function stubMedia(reduced: boolean) {
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: reduced && query.includes("reduce"),
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  }))
}

function stubWebgl(available: boolean) {
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockImplementation((() => (available ? {} : null)) as never)
}

function stage() {
  render(
    <SceneStage label="A test scene">
      <group />
    </SceneStage>
  )
  return document.querySelector("[data-scene]") as HTMLElement
}

beforeEach(() => {
  stubMedia(false)
  stubWebgl(true)
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe("SceneStage", () => {
  it("draws continuously by default, with the pixel ratio clamped to 2", () => {
    const el = stage()
    expect(el.dataset.paused).toBe("false")
    expect(canvasProps.last.frameloop).toBe("always")
    expect(canvasProps.last.dpr).toEqual([1, 2])
    expect(screen.getByRole("button", { name: "Pause" })).toBeTruthy()
  })

  it("draws on demand and offers Play under reduced motion, and Play starts it", async () => {
    stubMedia(true)
    const el = stage()
    expect(el.dataset.paused).toBe("true")
    expect(canvasProps.last.frameloop).toBe("demand")
    await userEvent.click(screen.getByRole("button", { name: "Play" }))
    expect(el.dataset.paused).toBe("false")
    expect(canvasProps.last.frameloop).toBe("always")
  })

  it("pauses when the tab is hidden", () => {
    const el = stage()
    vi.spyOn(document, "visibilityState", "get").mockReturnValue("hidden")
    act(() => void document.dispatchEvent(new Event("visibilitychange")))
    expect(el.dataset.paused).toBe("true")
    expect(canvasProps.last.frameloop).toBe("demand")
  })

  it("says 3D is unavailable, and mounts no canvas, where WebGL is missing", () => {
    stubWebgl(false)
    const el = stage()
    expect(screen.getByText("3D is unavailable")).toBeTruthy()
    expect(screen.queryByTestId("canvas")).toBeNull()
    expect(screen.queryByRole("button")).toBeNull()
    expect(el.dataset.ready).toBe("false")
  })
})
