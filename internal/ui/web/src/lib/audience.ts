import { useMemo } from "react"

import { derivePersona, viewOf, type AudienceView, type Persona, type PersonaFacts } from "@/lib/persona"

export type Audience = { persona: Persona; view: AudienceView }

/** Who is looking and which view they read, from the viewer's role in the team that owns what the page shows. */
export function useAudience(facts: PersonaFacts): Audience {
  const { operator, role, access, testing } = facts
  return useMemo(() => {
    const persona = derivePersona({ operator, role, access, testing })
    return { persona, view: viewOf(persona) }
  }, [operator, role, access, testing])
}
