import {
  Binoculars,
  Broom,
  Bug,
  CheckCircle,
  ClipboardText,
  Compass,
  Eye,
  FlowArrow,
  GitMerge,
  Hammer,
  Monitor,
  Package,
  PathIcon,
  RocketLaunch,
  Scales,
  ShieldCheck,
  TestTube,
  User,
  Wrench,
  Notebook,
  Circle,
  type Icon,
} from "@phosphor-icons/react"

export type StepInfo = { id: string; label: string; icon: Icon; description: string }

const plan: StepInfo = { id: "analyze", label: "Plan", icon: Compass, description: "Reads the conversation and plans what to build and how it will be tested." }
const build: StepInfo = { id: "engineer", label: "Build", icon: Hammer, description: "Writes the code for this part." }
const tests: StepInfo = { id: "qc", label: "Tests", icon: TestTube, description: "Builds the project and runs every automatic test in a sealed box with no internet." }
const screens: StepInfo = { id: "ui-check", label: "Screens", icon: Monitor, description: "Takes pictures of every screen and compares them with the test site." }
const tidy: StepInfo = { id: "deslop", label: "Tidy", icon: Broom, description: "Cleans up copied, unused and over-built code." }
const security: StepInfo = { id: "red-team", label: "Security", icon: ShieldCheck, description: "Looks for leaked secrets, unsafe packages and ways around sign-in." }
const review: StepInfo = { id: "code-review", label: "Review", icon: Eye, description: "A separate reviewer reads every change against what was asked for." }
const qa: StepInfo = { id: "qa", label: "Checks", icon: TestTube, description: "Runs the tests and takes pictures of every screen, then one reviewer reads the change against what was asked for." }
const policy: StepInfo = { id: "merge-policy", label: "Policy", icon: Scales, description: "Checks the change against the factory's rules before it joins the test site." }
const merge: StepInfo = { id: "merge", label: "Merge", icon: GitMerge, description: "Joins the finished part to the test site." }
const deploy: StepInfo = { id: "deploy-dry-run", label: "Pre-deploy", icon: RocketLaunch, description: "Practises the release without touching the live site." }
const watch: StepInfo = { id: "sre", label: "Watch", icon: Binoculars, description: "Checks that the test site still runs well after the change." }
const install: StepInfo = { id: "install-deps", label: "Install", icon: Package, description: "Installs the project's dependencies so it can be built." }

const roles: StepInfo[] = [
  { id: "context-creator", label: "Context", icon: Notebook, description: "Writes down what was asked and asks the open questions before work starts." },
  { id: "devops", label: "DevOps", icon: Wrench, description: "Sets up the build and checks that the project can be delivered." },
  { id: "orchestrator", label: "Orchestrator", icon: FlowArrow, description: "Runs the steps in order. It never calls a model." },
  { id: "strategist", label: "Strategy", icon: PathIcon, description: "Splits the conversation into parts and decides their order." },
]

const known = new Map<string, StepInfo>()
for (const s of [plan, build, tests, screens, tidy, security, review, qa, policy, merge, deploy, watch, install, ...roles]) known.set(s.id, s)
known.set("analyzer", plan)
known.set("static", tests)
known.set("report", { id: "report", label: "Report", icon: ClipboardText, description: "Writes the summary of what was done." })
known.set("human", { id: "human", label: "Conversation", icon: User, description: "The person's prompt, answers and confirmation." })
known.set("bootstrap", { id: "bootstrap", label: "Setup", icon: Wrench, description: "Sets up the project repository and checks that its baseline builds." })
known.set("release", { id: "release", label: "Release", icon: RocketLaunch, description: "Runs release checks on staging and opens the release pull request." })
known.set("bugbash", { id: "bugbash", label: "Bug bash", icon: Bug, description: "Manual testing steps tried on the staging site before release." })
known.set("live", { id: "live", label: "Live", icon: CheckCircle, description: "Promotes the verified staging artifact to production." })

export function stepInfo(id: string): StepInfo {
  const hit = known.get(id)
  if (hit) return hit
  const label = id ? id.replace(/[-_]+/g, " ").replace(/^./, (c) => c.toUpperCase()) : "Step"
  return { id, label, icon: Circle, description: `The ${label.toLowerCase()} step.` }
}

export const stepLabel = (id: string): string => stepInfo(id).label
