import { cleanup, render, screen } from "@testing-library/react"
import { afterEach, describe, expect, it } from "vitest"

import { Button } from "@/client/components/optics/button"

afterEach(cleanup)

describe("Button", () => {
  it("renders its text", () => {
    render(<Button>Save</Button>)
    expect(screen.getByRole("button", { name: "Save" })).toBeTruthy()
  })

  it("changes its look for the destructive variant", () => {
    render(<Button>Plain</Button>)
    render(<Button variant="destructive">Delete</Button>)
    const plain = screen.getByRole("button", { name: "Plain" }).className
    const destructive = screen.getByRole("button", { name: "Delete" }).className
    expect(destructive).toContain("from-destructive")
    expect(plain).not.toContain("from-destructive")
  })
})
