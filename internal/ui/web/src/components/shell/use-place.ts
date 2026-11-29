import { useApp } from "@/lib/store"
import { useNavContext } from "@/lib/nav-context"

/** The project the page belongs to, as the shell names it. A conversation with no project yet is a draft, under its temporary name. */
export type Place = { kind: "workspace" } | { kind: "project"; name: string } | { kind: "draft"; name: string; conversation: string }

export function usePlace(): Place {
  const nav = useNavContext()
  const draft = useApp((s) => (nav.kind === "conversation" ? s.home?.requests.find((r) => r.id === nav.id)?.draftProject : undefined))
  if (nav.kind === "project") return { kind: "project", name: nav.project }
  if (nav.kind === "conversation") {
    return nav.project ? { kind: "project", name: nav.project } : { kind: "draft", name: draft || "", conversation: nav.id }
  }
  return { kind: "workspace" }
}
