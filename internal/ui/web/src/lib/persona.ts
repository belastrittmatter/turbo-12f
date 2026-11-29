import type { ReqAccess } from "@/api/types"

/** Who is looking: the factory's administrator, a project's lead, a client, or someone invited to try the work. */
export type Persona = "operator" | "lead" | "client" | "tester"

/** The two ways to read an overview: for the person who asked for the work, or for the people who run it. */
export type AudienceView = "client" | "factory"

/** Which factory layout a persona gets. A client or tester who flips to the factory view sees the read-only checks layout. */
export type FactoryLayout = "operator" | "lead" | "checks"

export type PersonaFacts = {
  /** The session belongs to a factory Operator. */
  operator: boolean
  /** The viewer's level on the project the page is about. Leave out when the page has no project or the viewer has no access to it. */
  projectLevel?: "viewer" | "editor" | "operator"
  /** The viewer's rights on one conversation, when the page is one. */
  access?: ReqAccess
  /** The conversation belongs to a project, not just to the person who opened it. */
  inProject?: boolean
  /** The viewer was invited to try this work and holds no other role on it. */
  testing?: boolean
}

/**
 * The persona comes from rights the server already decided:
 * operators run the factory, project editors lead the work, and everyone else
 * (project viewers, and the person who opened and accepts their own conversation) is the client.
 */
export function derivePersona(f: PersonaFacts): Persona {
  if (f.operator || f.projectLevel === "operator") return "operator"
  if (f.projectLevel === "editor") return "lead"
  if (f.inProject && f.access?.editor) return "lead"
  if (f.testing && !f.access?.editor && !f.access?.acceptor) return "tester"
  return "client"
}

/** Clients start on the client view; everyone who works inside the factory starts on the factory view. */
export function defaultView(persona: Persona): AudienceView {
  return persona === "client" ? "client" : "factory"
}

export function resolveView(persona: Persona, saved: AudienceView | null): AudienceView {
  return saved ?? defaultView(persona)
}

export function factoryLayout(persona: Persona): FactoryLayout {
  if (persona === "operator") return "operator"
  if (persona === "lead") return "lead"
  return "checks"
}

export function parseView(raw: string | null | undefined): AudienceView | null {
  return raw === "client" || raw === "factory" ? raw : null
}

export function viewStorageKey(email: string): string {
  return `t12-audience:${email.trim().toLowerCase()}`
}

export const personaLabels: Record<Persona, string> = {
  operator: "Operator",
  lead: "Project lead",
  client: "Client",
  tester: "Tester",
}
