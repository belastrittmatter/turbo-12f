import { ArrowLeft } from "lucide-react"
import { Link, useLocation } from "react-router"

import { Button } from "@/client/components/optics/button"

export function NotFoundPage() {
  const { pathname } = useLocation()
  return (
    <section className="flex min-h-[50svh] flex-col items-center justify-center text-center">
      <p className="text-muted-foreground font-mono text-sm">404</p>
      <h1 className="mt-5">
        Page not <em>found</em>
      </h1>
      <p className="text-muted-foreground mt-5 max-w-md text-pretty">
        Nothing lives at <span className="text-foreground font-mono text-sm break-all">{pathname}</span>. It may have moved, or the link may be mistyped.
      </p>
      <Button size="lg" className="mt-9 h-9 px-4 text-sm" nativeButton={false} render={<Link to="/" />}>
        <ArrowLeft />
        Back to home
      </Button>
    </section>
  )
}
