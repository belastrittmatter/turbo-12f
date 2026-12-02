import { expect, test } from "vite-plus/test"

import type { ReqAccess } from "@/api/types"
import { derivePersona, factoryLayout, viewOf } from "@/lib/persona"

const none: ReqAccess = { editor: false, acceptor: false, run: false, signOff: false, manage: false }
const everything: ReqAccess = { editor: true, acceptor: true, run: true, signOff: true, manage: true }

test("an operator is an operator on any page", () => {
  expect(derivePersona({ operator: true })).toBe("operator")
  expect(derivePersona({ operator: true, role: "client", access: none })).toBe("operator")
  expect(derivePersona({ operator: false, role: "admin" })).toBe("lead")
})

test("owners and members of the owning team lead the work", () => {
  expect(derivePersona({ operator: false, role: "admin" })).toBe("lead")
  expect(derivePersona({ operator: false, role: "developer", access: everything })).toBe("lead")
})

test("a client of the owning team reads the client view; a viewer reads the factory's checks", () => {
  expect(derivePersona({ operator: false, role: "client" })).toBe("client")
  expect(derivePersona({ operator: false, role: "pm" })).toBe("viewer")
  expect(viewOf("client")).toBe("client")
  expect(viewOf("viewer")).toBe("factory")
})

test("the person who opened a personal conversation is a client even though they accept it", () => {
  expect(derivePersona({ operator: false, access: everything })).toBe("client")
  expect(derivePersona({ operator: false, role: "", access: everything })).toBe("client")
})

test("someone invited only to try the work is a tester, and any team role wins over testing", () => {
  expect(derivePersona({ operator: false, testing: true, access: none })).toBe("tester")
  expect(derivePersona({ operator: false, testing: true, role: "pm", access: none })).toBe("tester")
  expect(derivePersona({ operator: false, testing: true, role: "developer", access: everything })).toBe("lead")
  expect(derivePersona({ operator: false, testing: true, role: "client", access: none })).toBe("client")
  expect(derivePersona({ operator: false, testing: true, access: { ...none, acceptor: true } })).toBe("client")
  expect(derivePersona({ operator: true, testing: true })).toBe("operator")
})

test("only clients read the client view", () => {
  expect(viewOf("operator")).toBe("factory")
  expect(viewOf("lead")).toBe("factory")
  expect(viewOf("tester")).toBe("factory")
})

test("each persona gets its own factory layout, and viewers and testers get the read-only checks", () => {
  expect(factoryLayout("operator")).toBe("operator")
  expect(factoryLayout("lead")).toBe("lead")
  expect(factoryLayout("viewer")).toBe("checks")
  expect(factoryLayout("tester")).toBe("checks")
})
