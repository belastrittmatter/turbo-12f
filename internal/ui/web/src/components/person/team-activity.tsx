import { ActivitySection } from "@/components/person/activity-section"

export function TeamActivity({ slug, name }: { slug: string; name: string }) {
  return (
    <div className="mb-8">
      <ActivitySection key={slug} path={`/api/t/${encodeURIComponent(slug)}/activity`} label={`Activity of ${name}`} feed={false} />
    </div>
  )
}
