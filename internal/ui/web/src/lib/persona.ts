import type { ReqAccess, TeamRole } from "@/api/types"

/**
 * Who is looking: the factory's administrator, a member of the team that owns the project, a read-only factory person,
 * a client (pays and asks the team to deliver), or someone invited to try the work.
 */
export type Persona = "operator" | "lead" | "viewer" | "client" | "tester"

/** The two ways to read an overview: for the client who asked for the work, or for the people who run it. */
export type AudienceView = "client" | "factory"

/** Which factory layout a persona gets. A viewer or tester sees the read-only checks layout. */
export type FactoryLayout = "operator" | "lead" | "checks"

/** The viewer's role for a project, as the server decided it: "operator", or their role in the team that owns the project. */
export type ProjectRole = "operator" | TeamRole

export type PersonaFacts = {
  /** The session belongs to a factory Operator. */
  operator: boolean
  /** The viewer's role in the team that owns the project the page is about. Leave out when the page has no project. */
  role?: ProjectRole | ""
  /** The viewer's rights on one conversation, when the page is one. */
  access?: ReqAccess
  /** The viewer was invited to try this work and holds no other role on it. */
  testing?: boolean
}

/**
 * The view of a project is the viewer's role in the team that owns it, never a switch:
 * Operators run the factory, owners and members of the team lead the work, viewers read it, clients are the people
 * who asked for it. A page with no project (a person's own conversation) is read by its owner as the client.
 */
export function derivePersona(f: PersonaFacts): Persona {
  if (f.operator || f.role === "operator") return "operator"
  if (f.role === "owner" || f.role === "member") return "lead"
  if (f.role === "client") return "client"
  if (f.testing && !f.access?.editor && !f.access?.acceptor) return "tester"
  if (f.role === "viewer") return "viewer"
  return "client"
}

/** Clients read the client view; everyone who works in the factory reads the factory view. */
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
