import react from "@astrojs/react"
import tailwindcss from "@tailwindcss/vite"
import { defineConfig } from "astro/config"

export default defineConfig({
  site: "https://turbo-12f.ggff.net",
  output: "static",
  integrations: [react()],
  vite: { plugins: [tailwindcss()] },
})
