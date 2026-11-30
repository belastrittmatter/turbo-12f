import { ActivitySection } from "@/components/person/activity-section"

/** What the team's members did in the team's own projects, as the viewer may see it. Quiet when it cannot be read. */
export function TeamActivity({ slug, name }: { slug: string; name: string }) {
  return (
    <div className="mb-8">
      <ActivitySection key={slug} path={`/api/t/${encodeURIComponent(slug)}/activity`} label={`Activity of ${name}`} feed={false} />
    </div>
  )
}
