import { site } from "@/shared/site"

export function HomePage() {
  return (
    <>
      <h1 className="max-w-3xl">{site.description}</h1>
      <p className="text-muted-foreground mt-4">Replace this page with your own.</p>
    </>
  )
}
