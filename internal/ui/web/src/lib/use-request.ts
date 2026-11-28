import { useParams, useSearchParams } from "react-router"

import { useDetailed } from "@/components/view-switch"
import { apiPath, type ApiSlug } from "@/lib/request-tabs"
import { usePage, type Page } from "@/lib/use-page"

export function useRequestPage<T extends object>(tab: ApiSlug): { id: string; detailed: boolean; page: Page<T> } {
  const { id = "" } = useParams()
  const detailed = useDetailed()
  const pollMs = tab === "" || tab === "conversation" ? 2000 : tab === "overview" ? 10000 : 5000
  const page = usePage<T>(apiPath(id, tab, detailed), pollMs)
  return { id, detailed, page }
}

export function useSection<T extends string>(fallback: T, allowed: readonly T[]): [T, (s: T) => void] {
  const [params, setParams] = useSearchParams()
  const raw = params.get("section")
  const section = allowed.find((a) => a === raw) ?? fallback
  const set = (s: T) =>
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev)
        if (s === fallback) next.delete("section")
        else next.set("section", s)
        return next
      },
      { replace: true },
    )
  return [section, set]
}
