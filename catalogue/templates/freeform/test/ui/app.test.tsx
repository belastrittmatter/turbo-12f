import { cleanup, render, screen } from "@testing-library/react"
import { MemoryRouter } from "react-router"
import { afterEach, describe, expect, it } from "vitest"

import { App } from "@/client/App"

afterEach(cleanup)

function at(path: string) {
  render(
    <MemoryRouter initialEntries={[path]}>
      <App />
    </MemoryRouter>
  )
}

describe("App", () => {
  it("shows one main heading on the home page", () => {
    at("/")
    expect(screen.getAllByRole("heading", { level: 1 })).toHaveLength(1)
  })

  it("names the missing address on a page that does not exist, and links home", () => {
    at("/nope")
    expect(screen.getByRole("heading", { level: 1, name: "Page not found" })).toBeTruthy()
    expect(screen.getByText("/nope")).toBeTruthy()
    expect(screen.getByRole("link", { name: "Back to home" }).getAttribute("href")).toBe("/")
  })
})
