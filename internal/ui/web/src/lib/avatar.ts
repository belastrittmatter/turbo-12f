/**
 * A picture is one short descriptor, the same for a person's avatar and a team's icon: "" for the initials the app draws,
 * "preset:<name>" for a generated one, "blob:<sha256>" for an uploaded one. The names here match `access.AvatarPresets`.
 */
export const AVATAR_PRESETS = [
  "orchid-kerb",
  "chequer",
  "pit-lane",
  "apex",
  "slipstream",
  "paddock",
  "lights-out",
  "podium",
  "grid",
  "sector",
  "lap",
  "turbo",
] as const

export type AvatarPreset = (typeof AVATAR_PRESETS)[number]

export type Picture = { kind: "initials" } | { kind: "preset"; name: AvatarPreset } | { kind: "image"; url: string }

export function parsePicture(descriptor: string | undefined): Picture {
  if (!descriptor) return { kind: "initials" }
  const preset = descriptor.startsWith("preset:") ? descriptor.slice(7) : ""
  if ((AVATAR_PRESETS as readonly string[]).includes(preset)) return { kind: "preset", name: preset as AvatarPreset }
  const blob = descriptor.startsWith("blob:") ? descriptor.slice(5) : ""
  if (/^[0-9a-f]{64}$/.test(blob)) return { kind: "image", url: `/api/avatar/${blob}` }
  return { kind: "initials" }
}

/** Two letters from a name or an email. */
export function initialsOf(label: string): string {
  const parts = label.replace(/@.*$/, "").split(/[\s._-]+/).filter(Boolean)
  return ((parts[0]?.[0] ?? "?") + (parts.length > 1 ? (parts[1]?.[0] ?? "") : "")).toUpperCase()
}

export const presetLabels: Record<AvatarPreset, string> = {
  "orchid-kerb": "Orchid kerb",
  chequer: "Chequer",
  "pit-lane": "Pit lane",
  apex: "Apex",
  slipstream: "Slipstream",
  paddock: "Paddock",
  "lights-out": "Lights out",
  podium: "Podium",
  grid: "Grid",
  sector: "Sector",
  lap: "Lap",
  turbo: "Turbo",
}
