import type { GitHubRepo, GitHubRepoLanguage } from "@/api/types"
import { LANGUAGE_LOGO_PATHS } from "@/components/language-logos"
import { formatPercent } from "@/lib/format"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

export const MAX_REPO_LANGUAGES = 4

// GitHub linguist colors for common languages. The API sends the live linguist
// color; this table covers repositories whose breakdown is missing.
const linguistColors: Record<string, string> = {
  TypeScript: "#3178c6",
  JavaScript: "#f1e05a",
  Python: "#3572A5",
  Go: "#00ADD8",
  Rust: "#dea584",
  Java: "#b07219",
  Kotlin: "#A97BFF",
  Swift: "#F05138",
  "Objective-C": "#438eff",
  C: "#555555",
  "C++": "#f34b7d",
  "C#": "#178600",
  Ruby: "#701516",
  PHP: "#4F5D95",
  Dart: "#00B4AB",
  Scala: "#c22d40",
  Elixir: "#6e4a7e",
  Haskell: "#5e5086",
  Clojure: "#db5855",
  Lua: "#000080",
  Perl: "#0298c3",
  R: "#198CE7",
  Zig: "#ec915c",
  Nix: "#7e7eff",
  Shell: "#89e051",
  PowerShell: "#012456",
  HTML: "#e34c26",
  CSS: "#563d7c",
  SCSS: "#c6538c",
  Vue: "#41b883",
  Svelte: "#ff3e00",
  Astro: "#ff5a03",
  MDX: "#fcb32c",
  Markdown: "#083fa1",
  Dockerfile: "#384d54",
  Makefile: "#427819",
  HCL: "#844FBA",
  TeX: "#3D6117",
  "Jupyter Notebook": "#DA5B0B",
  "Vim Script": "#199f4b",
}

const neutralColor = "#8b8b8b"

export function languageColor(language: Pick<GitHubRepoLanguage, "name" | "color">): string {
  return language.color || linguistColors[language.name] || neutralColor
}

function luminance(hex: string): number {
  const m = /^#?([0-9a-f]{6})$/i.exec(hex)
  if (!m) return 1
  const n = Number.parseInt(m[1]!, 16)
  return (0.299 * ((n >> 16) & 255) + 0.587 * ((n >> 8) & 255) + 0.114 * (n & 255)) / 255
}

// Monogram for languages without a bundled brand mark.
function monogram(name: string): string {
  const letters = name.replace(/[^A-Za-z0-9]/g, "")
  return letters.length === 0 ? "?" : letters[0]!.toUpperCase() + (letters[1] ?? "").toLowerCase()
}

/** Top languages of a repository (≤ 4); falls back to the single primary language when no breakdown is known. */
export function repoLanguages(repo: Pick<GitHubRepo, "languages" | "language">): GitHubRepoLanguage[] {
  const list = repo.languages?.filter((l) => l.name && l.share > 0) ?? []
  if (list.length > 0) return list.slice(0, MAX_REPO_LANGUAGES)
  return repo.language ? [{ name: repo.language, share: 1 }] : []
}

export function languageLabel(language: GitHubRepoLanguage, withShare: boolean): string {
  return withShare ? `${language.name} ${formatPercent(language.share)}` : language.name
}

export function LanguageMark({ language, className }: { language: Pick<GitHubRepoLanguage, "name" | "color">; className?: string }) {
  const color = languageColor(language)
  const logo = LANGUAGE_LOGO_PATHS[language.name]
  // Near-black linguist colors vanish on dark surfaces, so those marks follow the text color instead.
  const glyph = luminance(color) < 0.35 ? "currentColor" : color
  return (
    <svg viewBox="0 0 16 16" role="img" aria-label={language.name} className={cn("text-foreground size-4 shrink-0", className)}>
      <title>{language.name}</title>
      <rect width="16" height="16" rx="4" fill={logo ? glyph : color} fillOpacity={logo ? 0.14 : 1} />
      {logo ? (
        <path d={logo} fill={glyph} transform="translate(2.6 2.6) scale(0.45)" />
      ) : (
        <text
          x="8"
          y="8.5"
          textAnchor="middle"
          dominantBaseline="central"
          fill={luminance(color) > 0.6 ? "#1a1a1a" : "#ffffff"}
          fontFamily="ui-sans-serif, system-ui, sans-serif"
          fontWeight="700"
          fontSize={monogram(language.name).length > 1 ? 7.5 : 9.5}
        >
          {monogram(language.name)}
        </text>
      )}
    </svg>
  )
}

export function LanguageBar({ languages, className }: { languages: GitHubRepoLanguage[]; className?: string }) {
  if (languages.length === 0) return null
  return (
    <div
      role="img"
      aria-label={languages.map((l) => languageLabel(l, true)).join(", ")}
      className={cn("bg-muted flex h-1.5 w-full overflow-hidden rounded-full", className)}
    >
      {languages.map((l) => (
        <Tip key={l.name} label={languageLabel(l, true)}>
          <span className="h-full" style={{ width: `${Math.max(l.share, 0.02) * 100}%`, backgroundColor: languageColor(l) }} />
        </Tip>
      ))}
    </div>
  )
}
