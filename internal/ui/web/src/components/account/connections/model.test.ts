import { expect, test } from "vitest"

import { ago, gcpProblem } from "@/components/account/connections/model"

test("when a run last used a connection is said in plain words", () => {
  const now = Date.parse("2026-11-30T12:00:00Z")
  expect(ago("2026-11-30T11:59:50Z", now)).toBe("just now")
  expect(ago("2026-11-30T11:15:00Z", now)).toBe("45 minutes ago")
  expect(ago("2026-11-30T09:00:00Z", now)).toBe("3 hours ago")
  expect(ago("2026-11-28T12:00:00Z", now)).toBe("2 days ago")
  expect(ago(undefined, now)).toBe("")
})

test("a Google Cloud project is checked for its ID shape and its location, in words", () => {
  expect(gcpProblem("my-project-123", "")).toBe("")
  expect(gcpProblem(" my-project-123 ", " europe-west4 ")).toBe("")
  expect(gcpProblem("my-project-123", "us")).toBe("")
  for (const bad of ["", "My Project", "My-Project-1", "123456789012", "abc", "my-project-", "a".repeat(31)]) {
    expect(gcpProblem(bad, ""), bad).toContain("project ID")
  }
  for (const bad of ["Global", "us central", "us/central1", "europe-west"]) {
    expect(gcpProblem("my-project-123", bad), bad).toContain("location")
  }
})
