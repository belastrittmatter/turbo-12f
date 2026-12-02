import { useEffect, type ComponentProps } from "react"
import { Link } from "react-router"

import { loadPeople, usePerson } from "@/lib/people"
import { cn } from "@/lib/utils"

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
