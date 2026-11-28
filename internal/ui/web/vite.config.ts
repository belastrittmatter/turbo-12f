import { fileURLToPath } from "node:url"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { defineConfig, type Plugin } from "vite-plus"

const api = process.env.T12_API ?? "http://127.0.0.1:8795"

type Patch = { file: RegExp; from: string; to: string }

// The server sends style-src 'self', which blocks <style> elements created at
// runtime. These libraries create one anyway; the patches below move their CSS
// into a stylesheet (sonner, vaul-base: imported from src/index.css) or into a
// constructable stylesheet, which CSP does not restrict (number-flow).
// Each patch throws when the library no longer matches, so an upgrade cannot
// silently bring the blocked <style> back.
const patches: Patch[] = [
  { file: /node_modules\/sonner\/dist\/index\.mjs$/, from: "function __insertCSS(code) {", to: "function __insertCSS(code) {\n  return\n" },
  { file: /node_modules\/vaul-base\/dist\/index\.mjs$/, from: "function __insertCSS(code) {", to: "function __insertCSS(code) {\n  return\n" },
  {
    file: /node_modules\/number-flow\/dist\/lite\.mjs$/,
    from: 'const c = document.createElement("style");\n      this.nonce && (c.nonce = this.nonce), c.textContent = P, this.shadowRoot.appendChild(c), ',
    to: "const c = new CSSStyleSheet();\n      c.replaceSync(P), this.shadowRoot.adoptedStyleSheets = [c], ",
  },
]

const cspSafeLibraries: Plugin = {
  name: "csp-safe-libraries",
  enforce: "pre",
  transform(code, id) {
    const patch = patches.find((p) => p.file.test(id))
    if (!patch) return null
    if (!code.includes(patch.from)) throw new Error(`csp-safe-libraries: ${id} changed; update the patch in vite.config.ts`)
    return { code: code.replace(patch.from, patch.to), map: null }
  },
}

export default defineConfig({
  plugins: [cspSafeLibraries, react(), tailwindcss()],
  resolve: { alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) } },
  build: { outDir: "dist", emptyOutDir: true, sourcemap: false, assetsInlineLimit: 0 },
  server: {
    port: 5173,
    proxy: {
      "/api": {
        target: api,
        changeOrigin: true,
        headers: { origin: api },
      },
    },
  },
  test: {
    environment: "jsdom",
    include: ["src/**/*.test.{ts,tsx}"],
    setupFiles: ["src/test-setup.ts"],
  },
  lint: {
    plugins: ["typescript", "react", "oxc"],
    ignorePatterns: ["dist/**", "src/components/optics/**", "src/hooks/**"],
  },
})
