import { CheckCircle, Circle, Flag, Lightbulb, ListChecks, Target, User, Warning } from "@phosphor-icons/react"
import type { ReactNode } from "react"

import type { ConversationPlan } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { cn } from "@/lib/utils"

function Section({ icon: Icon, title, children, className }: { icon: typeof Target; title: string; children: ReactNode; className?: string }) {
  return (
    <section className={cn("grid content-start gap-2.5", className)}>
      <h3 className="text-muted-foreground flex items-center gap-1.5 text-xs font-medium tracking-wider uppercase">
        <Icon className="size-3.5" aria-hidden /> {title}
      </h3>
      {children}
    </section>
  )
}

/** The plan as the person reads it before confirming: summary, scope, timeline, risks and assumptions, acceptance. */
export function PlanOverview({ plan }: { plan: ConversationPlan }) {
  const inScope = plan.scope.filter((r) => r.in)
  const outScope = plan.scope.filter((r) => !r.in)
  return (
    <div className="grid gap-6">
      <section aria-label="Summary" className="grid gap-1.5">
        {plan.title && <p className="text-lg leading-snug font-semibold text-balance">{plan.title}</p>}
        {plan.summary && <p className="text-muted-foreground text-sm leading-6 text-pretty">{plan.summary}</p>}
      </section>

      <Section icon={Target} title="Scope">
        <div className="overflow-x-auto rounded-xl border">
          <table className="w-full text-left text-sm">
            <thead className="bg-muted/50 text-muted-foreground text-xs">
              <tr>
                <th scope="col" className="w-24 px-3 py-2 font-medium">
                  Scope
                </th>
                <th scope="col" className="px-3 py-2 font-medium">
                  What
                </th>
                <th scope="col" className="hidden px-3 py-2 font-medium sm:table-cell">
                  Details
                </th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {inScope.map((r) => (
                <tr key={`in-${r.name}`}>
                  <td className="px-3 py-2 align-top">
                    <Badge variant="secondary" className="gap-1 text-[0.6875rem]">
                      <CheckCircle className="size-3 text-emerald-500" weight="fill" aria-hidden /> In
                    </Badge>
                  </td>
                  <th scope="row" className="px-3 py-2 align-top font-medium">
                    {r.name}
                    {r.detail && <span className="text-muted-foreground mt-0.5 block text-xs font-normal sm:hidden">{r.detail}</span>}
                  </th>
                  <td className="text-muted-foreground hidden px-3 py-2 align-top text-xs sm:table-cell">{r.detail}</td>
                </tr>
              ))}
              {outScope.map((r) => (
                <tr key={`out-${r.name}`} className="bg-muted/20">
                  <td className="px-3 py-2 align-top">
                    <Badge variant="outline" className="text-muted-foreground gap-1 text-[0.6875rem]">
                      <Circle className="size-3" aria-hidden /> Out
                    </Badge>
                  </td>
                  <th scope="row" className="text-muted-foreground px-3 py-2 align-top font-medium">
                    {r.name}
                  </th>
                  <td className="text-muted-foreground hidden px-3 py-2 align-top text-xs sm:table-cell">Left out for now.</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Section>

      <Section icon={Flag} title="Steps and who does them">
        <ol className="grid gap-0" aria-label="Timeline">
          {plan.steps.map((s, i) => (
            <li key={`${i}-${s.title}`} className="relative grid grid-cols-[1.75rem_1fr] gap-x-3 pb-4 last:pb-0">
              {i < plan.steps.length - 1 && <span aria-hidden className="bg-border absolute top-7 bottom-0 left-[0.8125rem] w-px" />}
              <span
                aria-hidden
                className={cn(
                  "z-10 grid size-7 place-items-center rounded-full border text-xs font-semibold tabular-nums",
                  s.owner === "You" ? "border-primary bg-primary text-primary-foreground" : "bg-background text-muted-foreground",
                )}
              >
                {s.owner === "You" ? <User className="size-3.5" weight="bold" /> : i + 1}
              </span>
              <div className="grid min-w-0 gap-1 pt-0.5">
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                  <p className="text-sm font-medium text-pretty">{s.title}</p>
                  <Badge variant={s.owner === "You" ? "default" : "outline"} className="text-[0.625rem]">
                    {s.owner}
                  </Badge>
                  <Badge variant="secondary" className="text-[0.625rem]">
                    {s.role}
                  </Badge>
                </div>
                <p className="text-muted-foreground text-xs text-pretty">{s.detail}</p>
              </div>
            </li>
          ))}
        </ol>
      </Section>

      {(plan.risks.length > 0 || plan.assumptions.length > 0) && (
        <div className="grid gap-6 md:grid-cols-2">
          <Section icon={Warning} title="Risks">
            {plan.risks.length > 0 ? (
              <ul className="grid gap-1.5 text-sm">
                {plan.risks.map((r) => (
                  <li key={r} className="flex gap-2 text-pretty">
                    <Warning className="mt-0.5 size-4 shrink-0 text-amber-500" aria-hidden /> <span>{r}</span>
                  </li>
                ))}
              </ul>
            ) : (
              <p className="text-muted-foreground text-sm">No special risks found in this plan.</p>
            )}
          </Section>
          <Section icon={Lightbulb} title="Assumptions we made for you">
            {plan.assumptions.length > 0 ? (
              <ul className="grid gap-2 text-sm">
                {plan.assumptions.map((a) => (
                  <li key={a.question} className="grid gap-0.5">
                    <span className="text-muted-foreground text-xs text-pretty">{a.question}</span>
                    <span className="font-medium text-pretty">{a.choice}</span>
                    {a.reason && <span className="text-muted-foreground text-xs text-pretty">{a.reason}</span>}
                  </li>
                ))}
              </ul>
            ) : (
              <p className="text-muted-foreground text-sm">Everything in this plan is something you said or agreed to.</p>
            )}
          </Section>
        </div>
      )}

      {plan.acceptance.length > 0 && (
        <Section icon={ListChecks} title="How we will know it is done">
          <div className="grid gap-4 md:grid-cols-2">
            {plan.acceptance.map((g) => (
              <div key={g.name} className="grid content-start gap-1.5 rounded-xl border p-3">
                <p className="text-sm font-medium">{g.name}</p>
                <ul className="grid gap-1.5">
                  {g.items.map((it) => (
                    <li key={it.id} className="flex gap-2 text-sm">
                      <Circle className="text-muted-foreground mt-0.5 size-4 shrink-0" aria-hidden />
                      <span className="grid min-w-0 gap-0.5">
                        <span className="text-pretty">{it.text}</span>
                        {it.scenarios.length > 0 && <span className="text-muted-foreground text-xs text-pretty">Checked by: {it.scenarios.join("; ")}</span>}
                      </span>
                    </li>
                  ))}
                </ul>
              </div>
            ))}
          </div>
        </Section>
      )}
    </div>
  )
}
