import type { ReactNode } from "react"
import { Link, useParams } from "react-router"

import { PageHeader } from "@/components/page"

export function useProjectName(): string {
  const { project = "" } = useParams()
  return project
}

export function projectPath(project: string, section = ""): string {
  const base = `/p/${encodeURIComponent(project)}`
  return section ? `${base}/${section}` : base
}

export function projectApi(project: string, section = ""): string {
  const base = `/api/p/${encodeURIComponent(project)}`
  return section ? `${base}/${section}` : base
}

/**
 * The frame every project page shares: a short noun title and the page's actions, no explanatory sentence (the page
 * shows what it is). Pages other than the project's own overview say which project they belong to with a link back
 * to it above the title; the overview passes `eyebrow={null}` because its title is the project.
 */
export function ProjectPageFrame({
  project,
  title,
  actions,
  eyebrow,
  children,
}: {
  project: string
  title: ReactNode
  actions?: ReactNode
  eyebrow?: ReactNode | null
  children: ReactNode
}) {
  const home =
    eyebrow === undefined ? (
      <Link to={projectPath(project)} className="hover:text-foreground underline-offset-4 hover:underline">
        {project}
      </Link>
    ) : (
      eyebrow
    )
  return (
    <>
      <PageHeader title={title} actions={actions} eyebrow={home} />
      {children}
    </>
  )
}

const units = ["B", "KB", "MB", "GB", "TB"]

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B"
  let value = bytes
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit++
  }
  return `${value >= 100 || unit === 0 ? Math.round(value) : value.toFixed(1)} ${units[unit]}`
}

export function shortId(tree: string): string {
  return tree.slice(0, 8)
}
