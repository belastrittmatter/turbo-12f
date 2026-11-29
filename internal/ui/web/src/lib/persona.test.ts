import { expect, test } from "vite-plus/test"

import type { ReqAccess } from "@/api/types"
import { defaultView, derivePersona, factoryLayout, parseView, resolveView, viewStorageKey } from "@/lib/persona"

const none: ReqAccess = { editor: false, acceptor: false, run: false }
const everything: ReqAccess = { editor: true, acceptor: true, run: true }

test("an operator is an operator on any page", () => {
  expect(derivePersona({ operator: true })).toBe("operator")
  expect(derivePersona({ operator: true, projectLevel: "viewer", access: none })).toBe("operator")
  expect(derivePersona({ operator: false, projectLevel: "operator" })).toBe("operator")
})

test("a project editor leads, on the project and on its conversations", () => {
  expect(derivePersona({ operator: false, projectLevel: "editor" })).toBe("lead")
  expect(derivePersona({ operator: false, inProject: true, access: everything })).toBe("lead")
})

test("a project viewer is a client", () => {
  expect(derivePersona({ operator: false, projectLevel: "viewer" })).toBe("client")
  expect(derivePersona({ operator: false, inProject: true, access: none })).toBe("client")
})

test("the person who opened a personal conversation is a client even though they accept it", () => {
  expect(derivePersona({ operator: false, inProject: false, access: everything })).toBe("client")
})

test("someone invited only to try the work is a tester, and any other role wins over testing", () => {
  expect(derivePersona({ operator: false, testing: true, access: none })).toBe("tester")
  expect(derivePersona({ operator: false, testing: true })).toBe("tester")
  expect(derivePersona({ operator: false, testing: true, inProject: true, access: everything })).toBe("lead")
  expect(derivePersona({ operator: false, testing: true, access: { ...none, acceptor: true } })).toBe("client")
  expect(derivePersona({ operator: true, testing: true })).toBe("operator")
})

test("clients open the client view and everyone else opens the factory view", () => {
  expect(defaultView("client")).toBe("client")
  expect(defaultView("operator")).toBe("factory")
  expect(defaultView("lead")).toBe("factory")
  expect(defaultView("tester")).toBe("factory")
})

test("a saved choice beats the default for every persona", () => {
  expect(resolveView("client", "factory")).toBe("factory")
  expect(resolveView("operator", "client")).toBe("client")
  expect(resolveView("client", null)).toBe("client")
  expect(resolveView("lead", null)).toBe("factory")
})

test("each persona gets its own factory layout, and clients and testers get the read-only checks", () => {
  expect(factoryLayout("operator")).toBe("operator")
  expect(factoryLayout("lead")).toBe("lead")
  expect(factoryLayout("client")).toBe("checks")
  expect(factoryLayout("tester")).toBe("checks")
})

test("only the two known views are read back from storage, keyed by user", () => {
  expect(parseView("client")).toBe("client")
  expect(parseView("factory")).toBe("factory")
  expect(parseView("detailed")).toBeNull()
  expect(parseView(null)).toBeNull()
  expect(viewStorageKey(" Lan@Example.com ")).toBe("t12-audience:lan@example.com")
})
