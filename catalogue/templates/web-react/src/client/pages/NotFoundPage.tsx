import { ArrowLeft } from "lucide-react"
import { Link, useLocation } from "react-router"

import { GridPattern } from "@/client/components/effects/grid-pattern"
import { Button } from "@/client/components/optics/button"

export function NotFoundPage() {
  const { pathname } = useLocation()
  return (
    <section className="relative flex min-h-[60svh] flex-col items-center justify-center overflow-hidden px-4 py-20 text-center sm:px-10">
      <GridPattern
        width={44}
        height={44}
        className="fill-transparent stroke-foreground/[0.07] [mask-image:radial-gradient(ellipse_60%_60%_at_50%_50%,black,transparent)]"
      />
      <div className="relative flex flex-col items-center">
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
      </div>
    </section>
  )
}
