import { createContext } from "react"

export type TopBar = {
  /** Where pages put their actions in the top bar. */
  slot: HTMLElement | null
  /** A page that honours Simple/Detailed registers here; the shell shows the switch while one is registered. */
  registerViewSwitch: () => () => void
}

export const TopBarContext = createContext<TopBar>({ slot: null, registerViewSwitch: () => () => undefined })
