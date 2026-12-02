import type { ReqAccess, TeamRole } from "@/api/types"

export type Persona = "operator" | "lead" | "viewer" | "client" | "tester"

export type AudienceView = "client" | "factory"

export type FactoryLayout = "operator" | "lead" | "checks"

export type ProjectRole = "operator" | TeamRole

export type PersonaFacts = {
  operator: boolean
  role?: ProjectRole | ""
  access?: ReqAccess
  testing?: boolean
}

export function derivePersona(f: PersonaFacts): Persona {
  if (f.operator || f.role === "operator") return "operator"
  if (f.role === "owner" || f.role === "member") return "lead"
  if (f.role === "client") return "client"
  if (f.testing && !f.access?.editor && !f.access?.acceptor) return "tester"
  if (f.role === "viewer") return "viewer"
  return "client"
}

export function viewOf(persona: Persona): AudienceView {
  return persona === "client" ? "client" : "factory"
}

export function factoryLayout(persona: Persona): FactoryLayout {
  if (persona === "operator") return "operator"
  if (persona === "lead") return "lead"
  return "checks"
}

export const personaLabels: Record<Persona, string> = {
  operator: "Operator",
  lead: "Team member",
  viewer: "Viewer",
  client: "Client",
  tester: "Tester",
}
