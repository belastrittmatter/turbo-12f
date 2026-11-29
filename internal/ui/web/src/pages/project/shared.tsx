import type { ReactNode } from "react"
import { useParams } from "react-router"

import { PageHeader } from "@/components/page"

export function useProjectName(): string {
  const { product = "" } = useParams()
  return product
}

export function projectPath(product: string, section = ""): string {
  const base = `/p/${encodeURIComponent(product)}`
  return section ? `${base}/${section}` : base
}

export function projectApi(product: string, section = ""): string {
  const base = `/api/p/${encodeURIComponent(product)}`
  return section ? `${base}/${section}` : base
}

export function ProjectPageFrame({
  product,
  title,
  description,
  actions,
  children,
}: {
  product: string
  title: ReactNode
  description?: ReactNode
  actions?: ReactNode
  children: ReactNode
}) {
  return (
    <>
      <PageHeader title={title} description={description} actions={actions} />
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
