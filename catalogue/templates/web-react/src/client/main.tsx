import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import { BrowserRouter } from "react-router"

import "./fonts"
import "./index.css"
import { App } from "./App"
import { applyColorScheme } from "./lib/color-scheme"

applyColorScheme(document.documentElement)

const root = document.getElementById("root")
if (!root) throw new Error("missing #root")

createRoot(root).render(
  <StrictMode>
    <BrowserRouter>
      <App />
    </BrowserRouter>
  </StrictMode>
)
