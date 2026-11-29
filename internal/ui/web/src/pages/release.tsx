import type { AcceptancePage, BugbashPage, ReleasePage, SettingsPage } from "@/api/types"
import { Loaded, PageSkeleton } from "@/components/page"
import { RequestFrame } from "@/components/request-frame"
import { SignoffSummary } from "@/components/signoff/summary"
import { Chips } from "@/components/ui-kit"
import { BugbashSection } from "@/pages/bugbash"
import { ChecksSection } from "@/pages/acceptance"
import { QualitySection } from "@/pages/quality"
import { ReportSection } from "@/pages/report"
import { formatNumber } from "@/lib/format"
import { apiPath, type SignoffSection } from "@/lib/request-tabs"
import { useApp } from "@/lib/store"
import { useActions } from "@/lib/use-actions"
import { usePage } from "@/lib/use-page"
import { useRequestPage, useSection } from "@/lib/use-request"

const sections: readonly SignoffSection[] = ["gate", "bugbash", "checks", "report", "quality"]

export function SignoffTab() {
  const { id, detailed, page } = useRequestPage<ReleasePage>("release")
  const bugbash = usePage<BugbashPage>(apiPath(id, "bugbash", detailed), 5000)
  const checks = usePage<AcceptancePage>(apiPath(id, "acceptance", detailed), 10000)
  const settings = usePage<SettingsPage>(apiPath(id, "settings", detailed), 10000)
  const { pending, run } = useActions(() => {
    page.refetch()
    settings.refetch()
  })
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const [requested, setSection] = useSection<SignoffSection>("gate", sections)
  const section = requested === "quality" && !operator ? "gate" : requested
  const bb = bugbash.data
  const tried = bb ? bb.steps.filter((s) => s.result !== "").length : 0
  const bugbashLabel = bb && !bb.notYet && bb.steps.length > 0 ? `Bug bash ${formatNumber(tried)}/${formatNumber(bb.steps.length)}` : "Bug bash"
  const options: { value: SignoffSection; label: string }[] = [
    { value: "gate", label: "Summary" },
    { value: "bugbash", label: bugbashLabel },
    { value: "checks", label: "Checks" },
    { value: "report", label: "Report" },
    ...(operator ? [{ value: "quality" as const, label: "Quality" }] : []),
  ]

  return (
    <RequestFrame id={id} page={page}>
      <div className="space-y-4">
        <Chips label="Sign-off section" value={section} onChange={setSection} options={options} />
        {section === "bugbash" ? (
          <BugbashSection id={id} detailed={detailed} page={bugbash} />
        ) : section === "report" ? (
          <ReportSection id={id} detailed={detailed} />
        ) : section === "checks" ? (
          <ChecksSection detailed={detailed} page={checks} />
        ) : section === "quality" ? (
          <QualitySection id={id} detailed={detailed} />
        ) : (
          <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
            {(d) => <SignoffSummary key={detailed ? "detailed" : "simple"} d={d} id={id} detailed={detailed} bugbash={bugbash.data} checks={checks.data} settings={settings.data} pending={pending} run={run} />}
          </Loaded>
        )}
      </div>
    </RequestFrame>
  )
}
