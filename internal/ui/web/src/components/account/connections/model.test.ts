import { expect, test } from "vitest"

import type { ConnectionView } from "@/api/types"
import { personalHeadline } from "@/components/account/connections/model"

const c = (kind: ConnectionView["kind"], connected: boolean, extra: Partial<ConnectionView> = {}): ConnectionView => ({ kind, name: kind === "github" ? "GitHub" : kind, connected, ...extra })

test("the headline names what the person still has to connect", () => {
  expect(personalHeadline([c("github", false), c("agy", false)])).toMatchObject({ headline: "Connect your accounts to run conversations", attention: "needs-you" })
  expect(personalHeadline([c("github", true), c("agy", false)])).toMatchObject({ headline: "Connect an AI tool to run conversations", attention: "needs-you" })
  expect(personalHeadline([c("github", false), c("claude", true, { name: "Claude" })])).toMatchObject({ headline: "Connect GitHub so runs use your repositories" })
  expect(personalHeadline([c("github", true), c("agy", true, { name: "agy" }), c("claude", true, { name: "Claude" })])).toMatchObject({
    headline: "Your connections are ready",
    sub: "Runs use your own GitHub and agy and Claude.",
    attention: "none",
  })
})

test("an expired GitHub sign-in is the first thing to fix", () => {
  expect(personalHeadline([c("github", true, { reconnect: true }), c("agy", true)])).toMatchObject({ headline: "Sign in with GitHub again", attention: "failed" })
})
