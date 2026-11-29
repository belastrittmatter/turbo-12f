import { ChatCircleText, ListChecks, Rocket } from "@phosphor-icons/react"
import type { ReactNode } from "react"

import { ThemeSwitch } from "@/components/app-shell"
import { Brand } from "@/components/brand"
import { Toaster } from "@/components/optics/sonner"

const points = [
  { icon: ChatCircleText, text: "Say what you want in your own words and answer a few questions." },
  { icon: ListChecks, text: "Follow every part from plan to test, with the checks that back it." },
  { icon: Rocket, text: "Try it on the test site, then release it when you are happy." },
]

export function AuthLayout({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="bg-background flex min-h-screen w-full flex-col supports-[height:100dvh]:min-h-dvh">
      <header className="flex items-center justify-between gap-4 px-4 py-4 sm:px-8">
        <Brand />
        <ThemeSwitch />
      </header>
      <div className="turbo-plum-divider" aria-hidden />
      <main id="main" className="flex flex-1 flex-col items-center justify-center gap-10 px-4 py-8">
        <div className="bg-card w-full max-w-md rounded-2xl border p-6 shadow-sm sm:p-8">
          <h1 className="text-3xl leading-tight font-semibold">{title}</h1>
          {children}
        </div>
        <ul className="hidden w-full max-w-4xl gap-6 sm:[@media(min-height:820px)]:grid sm:grid-cols-3">
          {points.map((p) => (
            <li key={p.text} className="text-muted-foreground flex items-start gap-3 text-sm">
              <span className="bg-muted grid size-8 shrink-0 place-items-center rounded-lg border">
                <p.icon className="text-foreground size-4" aria-hidden />
              </span>
              <span className="pt-1.5 text-pretty">{p.text}</span>
            </li>
          ))}
        </ul>
      </main>
      <footer aria-hidden className="bg-plum-rule h-2.5 w-full" />
      <Toaster />
    </div>
  )
}
