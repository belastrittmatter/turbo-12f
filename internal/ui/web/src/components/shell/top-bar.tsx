import { createContext } from "react"

export type TopBar = {
  slot: HTMLElement | null
  registerViewSwitch: () => () => void
}

export const TopBarContext = createContext<TopBar>({ slot: null, registerViewSwitch: () => () => undefined })
