import { Monitor, Moon, Sun, type Icon } from "@phosphor-icons/react"

import type { ThemePref } from "@/lib/theme"

export const themeLabels: Record<ThemePref, string> = { system: "System", light: "Light", dark: "Dark" }
export const themeIcons: Record<ThemePref, Icon> = { system: Monitor, light: Sun, dark: Moon }
export const themeOrder: ThemePref[] = ["light", "dark", "system"]
