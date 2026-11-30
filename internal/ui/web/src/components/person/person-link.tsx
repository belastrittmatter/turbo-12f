import { useEffect, type ComponentProps } from "react"
import { Link } from "react-router"

import { loadPeople, usePerson } from "@/lib/people"
import { cn } from "@/lib/utils"

/**
 * Wraps a person, given by email, in a link to their page when the viewer may know their handle (they share a team, or it
 * is the viewer). Anyone else stays plain text: a page cannot be opened without a handle to open it by.
 */
export function PersonLink({ email, children, className, ...rest }: { email: string } & Omit<ComponentProps<typeof Link>, "to">) {
  const person = usePerson(email)
  useEffect(() => {
    void loadPeople()
  }, [])
  if (!person?.handle) return <>{children}</>
  return (
    <Link {...rest} to={`/u/${encodeURIComponent(person.handle)}`} className={cn("underline-offset-4 hover:underline focus-visible:underline", className)}>
      {children}
    </Link>
  )
}
