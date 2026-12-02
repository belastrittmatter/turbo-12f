import { Link, useLocation } from "react-router"

export function NotFoundPage() {
  const { pathname } = useLocation()
  return (
    <section className="flex min-h-[50svh] flex-col items-center justify-center text-center">
      <p className="text-muted-foreground font-mono text-sm">404</p>
      <h1 className="mt-5">Page not found</h1>
      <p className="text-muted-foreground mt-5 max-w-md text-pretty">
        Nothing lives at <span className="text-foreground font-mono text-sm break-all">{pathname}</span>. It may have moved, or the link may be mistyped.
      </p>
      <Link to="/" className="mt-9 underline underline-offset-4">
        Back to home
      </Link>
    </section>
  )
}
