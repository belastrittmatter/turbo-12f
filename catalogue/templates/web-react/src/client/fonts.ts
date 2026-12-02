// Default look: Geist Sans for text and headings, Geist Mono for numbers, dates and code.
import "@fontsource-variable/geist"
import "@fontsource-variable/geist-mono"
// Noto fills the scripts Geist lacks. fontsource splits it by unicode-range, so the Vietnamese, Cyrillic, Greek,
// Devanagari... subsets download only when a page shows those letters; an English page fetches none of them.
import "@fontsource-variable/noto-sans"
import "@fontsource-variable/noto-sans-mono"
// Nerd Font icons (private-use glyphs); fetched only when a page shows one.
import "./fonts.css"

// Optional looks: the packages below are installed but not loaded. To switch, import the one you want here and put
// its family name first in the matching --font-* variable in index.css.
//   Serif headings:  import "./fonts/geist-serif.css"                  "Geist Serif"
//                    import "@fontsource-variable/fraunces"            "Fraunces Variable"
//                    import "@fontsource-variable/playfair-display"    "Playfair Display Variable"
//                    import "@fontsource-variable/lora"                "Lora Variable"
//   Script (--font-script, `font-script` class, for a highlighted word or a logo):
//                    import "@fontsource-variable/dancing-script"      "Dancing Script Variable"
//                    import "@fontsource-variable/caveat"              "Caveat Variable"
//                    import "@fontsource/great-vibes"                  "Great Vibes"
//                    import "@fontsource/pacifico"                     "Pacifico"
//   Other text:      "@fontsource-variable/inter" "Inter Variable", "dm-sans" "DM Sans Variable",
//                    "manrope" "Manrope Variable", "plus-jakarta-sans" "Plus Jakarta Sans Variable"
//   Other mono:      "@fontsource-variable/jetbrains-mono" "JetBrains Mono Variable",
//                    "@fontsource/maple-mono" "Maple Mono"
