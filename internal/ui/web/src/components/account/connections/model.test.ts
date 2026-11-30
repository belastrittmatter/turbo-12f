import { expect, test } from "vitest"

import type { ConnectionView } from "@/api/types"
import { agySummary, ago, gcpProblem, personalHeadline } from "@/components/account/connections/model"

const c = (kind: ConnectionView["kind"], connected: boolean, extra: Partial<ConnectionView> = {}): ConnectionView => ({ kind, name: kind === "github" ? "GitHub" : kind, connected, ...extra })

test("the headline names what the person still has to connect", () => {
  expect(personalHeadline([c("github", false), c("agy", false)])).toMatchObject({ headline: "Connect your accounts to run conversations", attention: "needs-you" })
  expect(personalHeadline([c("github", true), c("agy", false)])).toMatchObject({ headline: "Connect an AI tool to run conversations", attention: "needs-you" })
  expect(personalHeadline([c("github", false), c("omp", true, { name: "omp" })])).toMatchObject({ headline: "Connect GitHub so runs use your repositories" })
  expect(personalHeadline([c("github", true), c("agy", true, { name: "agy" }), c("omp", true, { name: "omp" })])).toMatchObject({
    headline: "Your connections are ready",
    sub: "Runs use your own GitHub and agy and omp.",
    attention: "none",
  })
})

test("an expired GitHub sign-in is the first thing to fix", () => {
  expect(personalHeadline([c("github", true, { reconnect: true }), c("agy", true)])).toMatchObject({ headline: "Sign in with GitHub again", attention: "failed" })
})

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

test("agy says whose licence its runs use", () => {
  expect(agySummary(c("agy", true, { licence: "Google Cloud project my-proj-123 (global)" }))).toBe("agy runs use your own Gemini access. Licence: Google Cloud project my-proj-123 (global).")
  expect(agySummary(c("agy", true, { licence: "Personal Google account" }))).toContain("Personal Google account")
  expect(agySummary(c("agy", true))).toBe("agy runs use your own Gemini access.")
})
