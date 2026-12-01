import { expect, test } from "vite-plus/test"

import { isNewConversation, landingPath } from "@/lib/landing"

test("a conversation that is still asking with nothing planned is new; planning or any later state is under way", () => {
  expect(isNewConversation({ state: "asking", tasksTotal: 0 })).toBe(true)
  expect(isNewConversation({ state: "asking", tasksTotal: 3 })).toBe(false)
  expect(isNewConversation({ state: "confirmed", tasksTotal: 0 })).toBe(false)
  expect(isNewConversation({ state: "building", tasksTotal: 4 })).toBe(false)
  expect(isNewConversation({ state: "done:released", tasksTotal: 4 })).toBe(false)
})

test("opening a conversation lands on the chat while it is new or unknown, and on Overview once it is under way", () => {
  expect(landingPath("r1", { state: "asking", tasksTotal: 0 })).toBe("/c/r1")
  expect(landingPath("r1")).toBe("/c/r1")
  expect(landingPath("r1", { state: "building", tasksTotal: 2 })).toBe("/c/r1/overview")
  expect(landingPath("r1", { state: "asking", tasksTotal: 2 })).toBe("/c/r1/overview")
})
