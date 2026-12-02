import { fileURLToPath } from "node:url"
import react from "@vitejs/plugin-react"
import { defineConfig } from "vitest/config"

const alias = { "@": fileURLToPath(new URL("./src", import.meta.url)) }

export default defineConfig({
  test: {
    projects: [
      { resolve: { alias }, test: { name: "worker", environment: "node", include: ["test/worker/**/*.test.ts"] } },
      {
        plugins: [react()],
        resolve: { alias },
        test: { name: "ui", environment: "jsdom", include: ["test/ui/**/*.test.ts", "test/ui/**/*.test.tsx"] },
      },
    ],
  },
})
