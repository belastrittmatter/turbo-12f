import "@/lib/store"
import "@fontsource/instrument-serif/latin-400.css"
import "./fonts.css"
import "./index.css"

import { CSPProvider } from "@base-ui/react/csp-provider"
import { Analytics } from "@vercel/analytics/react"
import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import { BrowserRouter } from "react-router"

import { App } from "@/app"

const root = document.getElementById("root")
if (!root) throw new Error("missing #root")

createRoot(root).render(
  <StrictMode>
    <CSPProvider disableStyleElements>
      <BrowserRouter>
        <App />
      </BrowserRouter>
      {import.meta.env.VITE_VERCEL_ANALYTICS === "1" && <Analytics />}
    </CSPProvider>
  </StrictMode>,
)
