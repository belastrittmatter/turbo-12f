import { fileURLToPath } from "node:url"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { defineConfig } from "vite"

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: { alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) } },
  build: {
    outDir: "dist/client",
    emptyOutDir: true,
    // The 3D engine (three, react-three-fiber) is about 1.2 MB before compression and changes rarely, so it gets its own
    // file: a change to the app does not make a returning visitor download it again. The limit is its size.
    chunkSizeWarningLimit: 1300,
    rolldownOptions: {
      output: { codeSplitting: { groups: [{ name: "three", test: /node_modules[\\/](three|@react-three)[\\/]/ }] } },
    },
  },
})
