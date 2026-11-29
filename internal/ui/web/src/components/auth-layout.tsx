import { useEffect, useRef, type ReactNode } from "react"

import { ThemeSwitch } from "@/components/app-shell"
import { Brand } from "@/components/brand"
import { Toaster } from "@/components/optics/sonner"
import { cn } from "@/lib/utils"

const stages = [
  { name: "Ask", text: "Say what you want in your own words and answer a few questions." },
  { name: "Build", text: "Follow every part from plan to test, with the checks that back it." },
  { name: "Release", text: "Try it on the test site, then release it when you are happy." },
]

const LIGHTS = 5
const LIGHTS_SEEN = "t12.lights"

/**
 * The start lights: five go on one by one, then all go out. It runs once per browser session, and never when
 * the person asked for reduced motion; the lights then rest dim.
 */
function StartLights() {
  const row = useRef<HTMLSpanElement>(null)
  useEffect(() => {
    const dots = Array.from(row.current?.children ?? [])
    try {
      if (typeof Element.prototype.animate !== "function" || sessionStorage.getItem(LIGHTS_SEEN) || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return
      sessionStorage.setItem(LIGHTS_SEEN, "1")
    } catch {
      return
    }
    const beat = 260
    const animations = dots.map((dot, i) =>
      dot.animate(
        [
          { backgroundColor: "var(--plum-rule)", boxShadow: "0 0 0 0 transparent", offset: 0 },
          { backgroundColor: "var(--primary)", boxShadow: "0 0 10px 1px var(--primary)", offset: 0.01 },
          { backgroundColor: "var(--primary)", boxShadow: "0 0 10px 1px var(--primary)", offset: 0.99 },
          { backgroundColor: "var(--plum-rule)", boxShadow: "0 0 0 0 transparent", offset: 1 },
        ],
        { delay: i * beat, duration: (LIGHTS - i) * beat + 700, fill: "backwards" },
      ),
    )
    return () => animations.forEach((a) => a.cancel())
  }, [])
  return (
    <span ref={row} aria-hidden className="flex items-center gap-2">
      {Array.from({ length: LIGHTS }, (_, i) => (
        <span key={i} className="bg-plum-rule size-2.5 rounded-full" />
      ))}
    </span>
  )
}

export function AuthLayout({ title, lights = false, children }: { title: string; lights?: boolean; children: ReactNode }) {
  return (
    <div className="bg-background flex min-h-screen w-full flex-col supports-[height:100dvh]:min-h-dvh">
      <header className="flex items-center justify-between gap-4 px-4 py-4 sm:px-8">
        <Brand />
        <ThemeSwitch />
      </header>
      <div className="turbo-plum-divider" aria-hidden />
      <main id="main" className="mx-auto grid w-full max-w-5xl flex-1 items-center gap-12 px-4 py-10 sm:px-8 lg:grid-cols-[minmax(0,24rem)_minmax(0,1fr)] lg:gap-24">
        <div className="w-full max-w-sm justify-self-center lg:justify-self-start">
          {lights && (
            <div className="mb-6">
              <StartLights />
            </div>
          )}
          <h1 className="text-3xl leading-tight font-semibold text-balance">{title}</h1>
          {children}
        </div>
        <ol className="hidden lg:block" aria-label="How it goes">
          {stages.map((s, i) => (
            <li key={s.name} className="relative pb-9 pl-8 last:pb-0">
              <span aria-hidden className={cn("absolute top-2 left-0 size-2.5 rounded-full", i === 0 ? "bg-primary ring-primary/25 ring-4" : "bg-plum-rule")} />
              {i < stages.length - 1 && <span aria-hidden className={cn("absolute top-5 bottom-0 left-[4.5px] w-px", i === 0 ? "bg-primary/40" : "bg-plum-rule")} />}
              <p className="text-lg font-semibold">{s.name}</p>
              <p className="text-muted-foreground mt-1 max-w-xs text-sm text-pretty">{s.text}</p>
            </li>
          ))}
        </ol>
      </main>
      <footer aria-hidden className="bg-plum-rule h-2.5 w-full" />
      <Toaster />
    </div>
  )
}
