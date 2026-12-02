import { render, screen } from "@testing-library/react"
import { MemoryRouter } from "react-router"
import { afterEach, beforeEach, expect, test } from "vite-plus/test"

import { NeedsYou } from "@/components/project/needs-you"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv } from "@/lib/test-utils"

beforeEach(() => {
  setupShellTestEnv("2026-12-02T10:00:00Z")
  resetAppStore(operatorUser)
})

afterEach(() => {
  teardownShellTestEnv()
})

test("a missing integration key is an amber row with the exact variable names and a link to the environment settings", () => {
  render(
    <MemoryRouter>
      <NeedsYou
        d={{
          requests: [],
          inbox: [{ request: "r-1", title: "Sign in with Google", what: "Add your Google key", kind: "key", lane: "", vars: ["GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET"], link: "/p/bakery/env" }],
        }}
        approvals={[]}
        canStart
        onChanged={() => {}}
      />
    </MemoryRouter>,
  )
  expect(screen.getByText("Add your Google key")).toBeTruthy()
  expect(screen.getByText("GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET")).toBeTruthy()
  const link = screen.getByRole("button", { name: "Add key" })
  expect(link.getAttribute("href")).toBe("/p/bakery/env")
})
