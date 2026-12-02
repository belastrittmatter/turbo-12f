import type { TeamRole } from "@/api/types"

export const teamRoleOptions: { value: TeamRole; label: string; hint: string }[] = [
  { value: "admin", label: "Admin", hint: "Does everything: people, roles, settings, running the factory and sign-off" },
  { value: "pm", label: "PM", hint: "Sees everything, answers the factory, adds notes and signs off; can't run it" },
  { value: "ba", label: "BA", hint: "Same as PM: sees everything, answers, adds notes and signs off; can't run it" },
  { value: "developer", label: "Developer", hint: "Runs the factory: chat, try again, notes; no people or settings" },
  { value: "client", label: "Client", hint: "Walk-through only: projects, conversations and test sites" },
]

export function roleLabel(role: string | undefined): string {
  return teamRoleOptions.find((o) => o.value === role)?.label ?? role ?? ""
}

export function cantSendReason(role: string | undefined): string {
  return `Your role (${roleLabel(role)}) can't send to the factory. Ask an admin for Developer.`
}
