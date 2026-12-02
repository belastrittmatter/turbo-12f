import { useMemo } from "react"

import { derivePersona, viewOf, type AudienceView, type Persona, type PersonaFacts } from "@/lib/persona"

export type Audience = { persona: Persona; view: AudienceView }

export function useAudience(facts: PersonaFacts): Audience {
  const { operator, role, access, testing } = facts
  return useMemo(() => {
    const persona = derivePersona({ operator, role, access, testing })
    return { persona, view: viewOf(persona) }
  }, [operator, role, access, testing])
}
