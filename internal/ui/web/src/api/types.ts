export type Level = "viewer" | "editor"
export type ReqAccess = { editor: boolean; acceptor: boolean; run: boolean }

export type Session =
  | {
      signedIn: false
      mail: boolean
      environment?: string
      stateBranch?: string
      bootstrap?: boolean
      tailscale?: string
      tailscaleAutoSignIn?: boolean
      pending?: { email: string; code: string }
    }
  | {
      signedIn: true
      mail: boolean
      environment?: string
      stateBranch?: string
      email: string
      operator: boolean
      hasPassword: boolean
      needsOnboarding?: boolean
      profileReady?: boolean
      displayName?: string
      handle?: string
      tailscale?: string
      currentTailscale?: string
      csrf: string
    }

export type UserProfile = {
  displayName?: string
  role?: string
  typicalAudience?: string
  generalContext?: string
  writingTone?: string
  conciseness?: "brief" | "balanced" | "thorough" | ""
  formality?: "casual" | "neutral" | "formal" | ""
  formattingNotes?: string
  writingSample?: string
  tradeoffPriority?: string
  decisionHeuristics?: string
  nonNegotiables?: string
  favoriteColors?: string[]
  visualMood?: string
  themeTone?: "light" | "dark" | "system" | ""
  observerMayAnswer?: string
  observerMustWait?: string
  updatedAt?: string
}

export type ProfileResponse = {
  email: string
  needsOnboarding: boolean
  profileReady: boolean
  profile: UserProfile
  warning?: string
  limits: {
    short: number
    long: number
    sample: number
    colors: number
  }
}

export type RequestSource = {
  ref: string
  url?: string
  title?: string
  state?: string
  author?: string
}

export type RequestRepository = {
  slug: string
  url?: string
  defaultBranch?: string
}

export type GitHubRepoLanguage = {
  name: string
  color?: string
  share: number
}

export type GitHubRepo = {
  fullName: string
  owner: string
  name: string
  description?: string
  defaultBranch: string
  htmlUrl: string
  language?: string
  pushedAt?: string
  private: boolean
  archived?: boolean
  canPush?: boolean
  languages?: GitHubRepoLanguage[]
  connectedProduct?: string
}

export type GitHubReposResponse = {
  authenticated: boolean
  error?: string
  repos: GitHubRepo[]
}

export type GitHubIssueSummary = {
  owner: string
  repo: string
  number: number
  ref: string
  url: string
  title: string
  state: string
  author?: string
  labels?: string[]
  updatedAt?: string
}

export type GitHubIssuesResponse = {
  authenticated: boolean
  repository: string
  maxIssues: number
  error?: string
  issues: GitHubIssueSummary[]
}

export type NotificationItem = {
  id: string
  kind: "needs" | "testing"
  request: string
  title: string
  what: string
  read: boolean
}

export type ArchivedProduct = {
  name: string
  repository?: string
  archivedAt?: string
  requests: number
}

export type KnownContact = {
  email: string
  handle?: string
  tailscale?: string
  operator?: boolean
  source?: string
}

export type ProductTeamRef = {
  slug: string
  name: string
}

export type TeamRole = "owner" | "member" | "viewer"

export type TeamSummary = {
  slug: string
  name: string
  description?: string
  role: string
  canManage: boolean
  memberCount: number
  productCount: number
  products: string[]
}

export type TeamMemberPending = { by: string; created: number }

export type TeamMemberView = {
  email: string
  name?: string
  handle?: string
  role: string
  operator: boolean
  pending?: TeamMemberPending
}

export type AccountTeam = {
  slug: string
  name: string
  role: string
  memberCount: number
  canManage: boolean
}

export type AccountProject = {
  name: string
  level: Level
  via: "direct" | "team" | "operator"
  team?: { slug: string; name: string }
}

export type AccountSettingsPage = {
  email: string
  handle?: string
  displayName?: string
  created: number
  operator: boolean
  hasPassword: boolean
  tailscale?: string
  currentTailscale?: string
  otherSessions: number
  teams: AccountTeam[]
  projects: AccountProject[]
  deleteBlockers: string[]
}

export type TeamProductRow = {
  name: string
  repository?: string
  healthy: boolean
  diagnostic?: string
  requests: number
  active: number
  released: number
  criteriaMet: number
  criteriaTotal: number
  spend: Spend
}

export type TeamPage = {
  slug: string
  name: string
  description?: string
  created: number
  createdBy?: string
  role: string
  canManage: boolean
  mail: boolean
  members: TeamMemberView[]
  products: TeamProductRow[]
  availableProducts: string[]
  teamRoles: TeamRoleStat[]
  contributors: ContributorStat[]
  spend: Spend
  totalRequests: number
  released: number
  criteriaMet: number
  criteriaTotal: number
  knownContacts?: KnownContact[]
}

export type ProductInheritedMember = {
  email: string
  role: string
  level: string
}

export type HomeRequest = {
  id: string
  title: string
  fullTitle: string
  product: string
  repository?: RequestRepository
  now: string
  state: string
  tasksDone: number
  tasksTotal: number
  updated: number
  running?: boolean
  pinned?: boolean
  source?: RequestSource
  sources?: RequestSource[]
}

export type Home = {
  requests: HomeRequest[]
  archivedRequests?: HomeRequest[]
  products: string[]
  productRepos?: Record<string, string>
  productTeams?: Record<string, string>
  productMaxIssues?: Record<string, number>
  maxIssues?: number
  seen: string[]
  teams?: TeamSummary[]
  inbox: { request: string; title: string; what: string }[]
  testing: string[]
  notifications?: NotificationItem[]
  archivedProducts?: ArchivedProduct[]
  productStats: { name: string; repository?: string; requests: number; active: number; level: "viewer" | "editor" | "operator"; healthy: boolean; diagnostic?: string }[]
}

export type CreateProductResponse = {
  ok: boolean
  product: {
    name: string
    repository?: string
    defaultBranch: string
    stagingBranch: string
    adopted?: boolean
    created?: boolean
    productType: string
    stack?: string
  }
}

export type ProductsPage = {
  seen: string[]
}

export type AccessPage = {
  users: { email: string; operator: boolean; hasPassword: boolean; tailscale?: string }[]
  teams: { product: string; members: { email: string; level: Level }[] }[]
  pending: { email: string; code: string; created: number; existing: boolean; operator: boolean; tailscale?: string }[]
  products: string[]
  knownContacts?: KnownContact[]
}

export type StepCell = "" | "done" | "running" | "sent-back" | "stopped"
export type Spend = { tokens: number; usd: number; estimatedUsd?: number; seconds: number }
export type ModelUse = { harness: string; model: string; thinking: string; runs: number; tokens: number; usd: number; seconds: number }
export type RoleCost = Spend & { role: string; runs: number; models: ModelUse[] }
export type FindingRow = { id: string; severity: "blocking" | "should-fix" | "note"; rule: string; path: string; line: number; message: string }
export type OpenFinding = { lane: string; laneTitle: string; role: string; step: string; severity: string; message: string }
export type EventRow = {
  seq: number
  ts: number
  type: string
  lane: string
  laneTitle: string
  role: string
  step: string
  text: string
  detail: string
}
export type Task = { lane: string; title: string; state: string; reason: string; resumable: boolean }
export type Lane = Task & { cells: StepCell[] }
export type StepSummary = {
  role: string
  step: string
  verdict: "pass" | "fail" | "blocked"
  stub: boolean
  findings: FindingRow[]
  did: string
  done: string[]
  notDone: string[]
  next: string
  seconds: number
  usd: number
  tokens: number
  started: number
  ended: number
}
export type LaneSummary = {
  lane: string
  title: string
  state: string
  reason: string
  steps: StepSummary[]
  sentBack: { from: string; kind: string; count: number }[]
  openFindings: OpenFinding[]
  cost: Spend
}

export type PageBase = {
  id: string
  product: string
  repository?: RequestRepository
  access: ReqAccess
  detailed: boolean
  title: string
  fullTitle: string
  now: string
  state: string
  source?: RequestSource
  sources?: RequestSource[]
  maxIssues?: number
}
export type Job = { busy: boolean; failed: string }
export type Preview = { running: boolean; url: string; other: string; failed: string }

export type OutcomeSummary = {
  tasksReady: number
  tasksTotal: number
  criteriaMet: number
  criteriaTotal: number
  foundDefects: number
  escapedDefects: number
  catchRate: number | null
  questions: number
  pendingOks: number
  decidedForYou: number
  extraTries: number
  advisorySlopCount: number
}

export type GateSummary = { name: string; status: string; detail: string }

export type FocusItem = {
  kind: string
  rule: string
  severity: string
  title: string
  detail: string
  lanes?: string[]
  count: number
  manifesto?: string[]
}

export type HumanReviewFocus = {
  decisions: FocusItem[]
  decisionsTotal: number
  risks: FocusItem[]
  risksTotal: number
  slop: FocusItem[]
  slopTotal: number
}

export type CheckCoverageSummary = {
  ran: number
  skipped: number
  noopTrue: number
  noopSteps?: string[]
  skippedSteps?: string[]
  unitNoop?: boolean
}

export type ReviewBrief = {
  authorship: string
  models: string[] | null
  outcomes: OutcomeSummary
  gates: GateSummary[]
  warnings: string[]
  proposalErrors: string[]
  focus: HumanReviewFocus
  checkCoverage?: CheckCoverageSummary
  volume: { lanes: number; tokens: number; usd: number; seconds: number }
}

export type OverviewPage = PageBase &
  Job & {
    steps: string[]
    lanes: Lane[]
    spend: Spend
    roles: RoleCost[]
    models: ModelUse[]
    extraTries: number
    openFindings: OpenFinding[]
    recent: EventRow[]
    bugbash: { tried: number; total: number; pass: number; fail: number; bugs: number } | null
    release: { state: "none" | "red" | "green" | "delivered"; standing: string; reasons: string[] }
    decisions: { total: number; chosen: number }
    quality: { catchRate: number | null; found: number; escaped: number; questions: number }
    outcomes: OutcomeSummary
    authorship: string
    warnings: string[]
    advisorySlop: FocusItem[]
    bound: boolean
    building: boolean
    preview: Preview
  }

export type ProgressPage = PageBase &
  Job & {
    steps: string[]
    lanes: Lane[]
    spend: Spend
    roles: RoleCost[]
    models: ModelUse[]
    extraTries: number
    openFindings: OpenFinding[]
    recent: EventRow[]
    bound: boolean
    building: boolean
    preview: Preview
  }

export type JobKind = "ask" | "run"
export type Halt = { job: JobKind; by: string; at: number }

export type ImageAttachment = {
  name: string
  mimeType: string
  bytes: number
  url: string
}

export type LiveActivity = {
  action: string
  label: string
  detail: string
  startedAt?: number
  lines?: string[]
}

export type ReleaseActions = {
  canSignOff: boolean
  canHold: boolean
  canRelease: boolean
}

export type QuestionKind = "single_choice" | "multi_select" | "style_palette" | "yes_no" | "text"

export type QuestionOption = {
  label: string
  value?: string
  description?: string
  recommended?: boolean
  colors?: string[]
}

export type ContextQuestion = {
  id?: string
  must_have: string
  text: string
  why?: string
  recommended?: string
  kind?: QuestionKind
  options?: QuestionOption[]
  allow_custom?: boolean
}

export type GivenAnswer = {
  id?: string
  must_have?: string
  question: string
  answer: string
}

export type MustHaveStatus = {
  key: string
  label: string
  given: boolean
  summary?: string
}

export type MockUIScenario = {
  id: string
  name: string
  given?: string[]
  when?: string[]
  then?: string[]
  readonly?: boolean
  error?: boolean
}

export type MockUIScreen = {
  id: string
  name: string
  description?: string
  capability?: string
  requirements?: string[]
  scenarios?: MockUIScenario[]
}

export type MockUIComment = {
  id: string
  n: number
  screen: string
  device: string
  selector: string
  label?: string
  x: number
  y: number
  pageX: number
  pageY: number
  viewW: number
  viewH: number
  note: string
  by: string
  at: number
  resolved?: boolean
  submitted?: boolean
  addressed?: number
}

export type MockUI = {
  title: string
  summary: string
  productType?: string
  look?: string
  design?: string
  template: string
  mood?: string
  brand?: string
  rev: number
  designed: boolean
  palette?: string[]
  screens: MockUIScreen[]
  comments: MockUIComment[]
  pending: number
  approved: boolean
  approvedBy?: string
  approvedAt?: number
  tokens?: Record<string, string>
}

export type GitHubManagedIssue = {
  number: number
  ref: string
  title: string
  url: string
  state: string
  kind?: string
}

export type GitHubProjectView = {
  repo: string
  url: string
  issues: GitHubManagedIssue[]
}

export type VisualPair = {
  what: string
  before: string
  after: string
  predicted: boolean
  screen: string
  width: number
  height: number
}

export type PlanScopeRow = { in: boolean; name: string; detail: string }

export type PlanStep = { title: string; detail: string; owner: string; role: string }

export type PlanAssumption = { question: string; choice: string; reason: string; changeable: boolean }

export type PlanAcceptItem = { id: string; text: string; priority: string; keeps?: boolean; scenarios: string[] }

export type PlanAcceptGroup = { name: string; items: PlanAcceptItem[] }

export type ConversationPlan = {
  title: string
  summary: string
  scope: PlanScopeRow[]
  steps: PlanStep[]
  risks: string[]
  assumptions: PlanAssumption[]
  acceptance: PlanAcceptGroup[]
}

export type ConversationPage = PageBase &
  Job & {
    messages: {
      from: "person" | "factory"
      text: string
      turn: number
      writer: string
      ts: number
      images?: ImageAttachment[]
      questions?: ContextQuestion[]
      answers?: GivenAnswer[]
    }[]
    pending: boolean
    gate: { open: boolean; reason: string }
    canDecide: boolean
    hasSuggestions: boolean
    questions?: ContextQuestion[]
    mustHaves?: MustHaveStatus[]
    mockUI?: MockUI
    plan?: ConversationPlan
    suggestedRepoName?: string
    repoConfirmed?: boolean
    githubOwner?: string
    githubProject?: GitHubProjectView
    confirmed: string
    plain: string | null
    confirmedPlain?: string
    needsName: boolean
    draft: string | null
    job: JobKind | ""
    working: boolean
    paused: Halt | null
    stopped: Halt | null
    bound: boolean
    building: boolean
    buildFailed?: string
    preview: Preview
    lanes: Lane[]
    recent: EventRow[]
    release: { state: "none" | "red" | "green" | "delivered"; standing: string; reasons: string[] }
    releaseActions: ReleaseActions
    pairs?: VisualPair[]
    activity?: LiveActivity
  }

export type DecisionsPage = PageBase &
  Job & {
    decisions: {
      id: string
      question: string
      options: string[]
      choice: string
      reason: string
      by: string
      decidedForYou: boolean
      changeable: boolean
    }[]
  }

export type QuestionChoice = { label: string; description?: string; recommended?: boolean; chosen?: boolean }

export type QuestionEntry = {
  id: string
  asker: string
  lane?: string
  turn?: number
  text: string
  why?: string
  options: QuestionChoice[]
  recommended?: string
  status: string
  answer: string
  by?: string
}

export type QuestionsPage = PageBase & Job & { questions: QuestionEntry[] }

export type ReportPage = PageBase & {
  asked: string[]
  tasks: Task[]
  ready: number
  chosen: { question: string; choice: string; reason: string }[]
  notDone: { title: string; state: string; why: string }[]
  checks: { role: string; text: string; verdict: "pass" | "fail" | "blocked"; result: string }[]
  catchRate: number | null
  found: number
  escaped: number
  questions: number
  bugbash: string
  cost: Spend & { extraTries: number }
  detail: null | {
    needsOk: { lane: string; rule: string; text: string }[]
    roleResults: { role: string; step: string; verdict: string; findings: number; stub: boolean }[]
    notDoneByRole: { role: string; text: string }[]
    costPerRole: RoleCost[]
    lanes: LaneSummary[]
  }
}

export type TracePage = PageBase & { lanes: LaneSummary[]; events: EventRow[] }

export type QualityPage = PageBase & {
  catchRate: number | null
  found: number
  questions: number
  escaped: { request: string; task: string; title: string; severity: string; causeClass: string }[]
  roles: { role: string; runs: number; passed: number; failed: number; blocked: number; findings: number }[]
  findingsBySeverity: { blocking: number; shouldFix: number; note: number }
  reworkByStep: { from: string; kind: string; count: number }[]
  extraTries: { used: number; free: number }
  openFindings: OpenFinding[]
}

export type SettingsPage = PageBase &
  Job & {
    opener: string
    created: number
    repo: string
    bound: boolean
    building: boolean
    preview: Preview
    testers: string[]
    canBuild: boolean
    canPreview: boolean
    canInviteTesters: boolean
  }

export type AcceptancePage = PageBase & {
  rows: {
    lane: string
    task: string
    id: string
    name: string
    tier: string
    test: string
    code: string[]
    result: string
  }[]
}

export type GateInfo = {
  green: boolean
  tree: string
  reasons: string[]
  requests: { request: string; standing: string }[]
  checks: { name: string; verdict: string }[]
  production: string
}

export type ReleasePage = PageBase &
  Job & {
    delivered: string
    notYet: string
    gateInfo: GateInfo | null
    needsOk: Task[]
    pairs: VisualPair[]
    review?: ReviewBrief
    standing: string
    inRelease: boolean
    canSignOff: boolean
    canHold: boolean
    canRelease: boolean
  }

export type BugbashStep = {
  n: number
  name: string
  journeyName: string
  journey: number
  scenario: string
  story: string
  checks: string
  start: string
  do: string
  expect: string
  whenSomethingGoesWrong: boolean
  result: "" | "pass" | "fail"
  note: string
  by: string
}

export type BugbashPage = PageBase &
  Job & {
    tester: boolean
    canTest: boolean
    notYet: string
    summary: string
    steps: BugbashStep[]
    backlog: { request: string; title: string; now: string; severity: string }[]
    testers: string[]
  }

export type TeamRoleStat = {
  role: string
  title: string
  responsibility: string
  runs: number
  passed: number
  failed: number
  blocked: number
  findings: number
  tokens: number
  usd: number
  estimatedUsd?: number
  seconds: number
  passRate: number
  effectiveness: number
  contributionShare: number
}

export type ContributorStat = {
  actor: string
  requestsOpened: number
  plansConfirmed: number
  tasksDelivered: number
  criteriaShipped: number
  released: number
  decisionsAnswered: number
  actions: number
  tokens: number
  usd: number
  estimatedUsd?: number
  shipRate: number
  score: number
  tags: string[]
}

export type MilestoneStat = {
  name: string
  sprint: number
  tasksTotal: number
  tasksDone: number
  tasksActive: number
  tasksBlocked: number
  requests: string[]
}

export type ProductDeliveryRow = {
  request: string
  title: string
  by?: string
  at: number
  promotion?: string
}

export type ProductUsageRow = {
  product: string
  requests: number
  released: number
  tokens: number
  usd: number
  seconds: number
}

export type ScorecardPage = {
  days: number
  detailed: boolean
  from: number
  to: number
  requests: number
  released: number
  merged: number
  questions: number
  criteriaMet: number
  criteriaTotal: number
  foundDefects: number
  escapedDefects: number
  catchRate: number | null
  advisorySlop: number
  tokens: number
  usd: number
  seconds: number
  activeDays?: number
  totalRuns?: number
  avgTokensPerReq?: number
  avgUsdPerReq?: number
  products?: ProductUsageRow[]
  models?: { harness: string; model: string; thinking: string; runs: number; tokens: number; usd: number; seconds: number }[]
  roles: { role: string; runs: number; passed: number; failed: number; blocked: number; findings: number; tokens: number; seconds: number }[]
  teamRoles: TeamRoleStat[]
  contributors: ContributorStat[]
  escalated: { cause: string; count: number }[]
  outcomes: { request: string; lane: string; decision: string; kind: string; value: string; why: string }[]
  proposals: { kind: string; window: string; count: number; bad: number; ratio: number; propose: string; status: string; name?: string; rule?: string; manifesto?: string[]; preview?: boolean }[]
  proposalErrors: string[]
  checkCoverage?: CheckCoverageSummary
  coverageWarnings?: string[]
  byDay: { date: string; requests: number; tokens: number; usd: number }[]
}

export type ProductRepository = {
  slug?: string
  url?: string
  defaultBranch?: string
  stagingBranch?: string
  productType?: string
  stack?: string
  healthy: boolean
  diagnostic?: string
}

export type ProductPage = {
  product: string
  team?: ProductTeamRef
  archived?: boolean
  archivedAt?: string
  level: "viewer" | "editor" | "operator"
  canStart: boolean
  canManageAccess: boolean
  memberCount: number
  repository: ProductRepository
  active: {
    conversations: number
    building: number
    needsYou: number
    approvals: number
  }
  inbox: { request: string; title: string; what: string }[]
  approvals: Approval[]
  preview: Preview
  release: {
    state: "green" | "red" | "idle" | "unavailable"
    green: boolean
    tree?: string
    primaryRequest?: string
    canSignOff: boolean
    canHold: boolean
    canRelease: boolean
    reasons: string[]
    requests: { request: string; standing: string }[]
    checks: { name: string; verdict: string }[]
    delivered: ProductDeliveryRow[]
  }
  observer: {
    on: boolean
    watching: boolean
    watchingProduct: boolean
    conversations: string[]
    status: ObserverStatus
    current: { request: string; product?: string; kind: ObserverKind; item: string } | null
    recent: ObserverEntry[]
  }
  requests: {
    id: string
    title: string
    now?: string
    opener?: string
    snapshotCount?: number
    state: string
    building: boolean
    busy: boolean
    needsYou: boolean
    source?: RequestSource
    sources?: RequestSource[]
    started: number
    updated: number
    lanes: number
    lanesDone: number
    criteriaMet: number
    criteriaTotal: number
    advisorySlop: number
    tokens: number
    usd: number
    estimatedUsd?: number
    seconds: number
  }[]
  started: number
  updated: number
  elapsed: number
  waiting: number
  spend: Spend
  models: { harness: string; model: string; thinking: string; runs: number; tokens: number; usd: number; seconds: number }[]
  teamRoles: TeamRoleStat[]
  contributors: ContributorStat[]
  milestones: MilestoneStat[]
  unreadable: number
  released: number
  tasksReady: number
  tasksTotal: number
  criteriaMet: number
  criteriaTotal: number
  found: number
  escaped: number
  catchRate: number | null
  questions: number
  advisorySlop: number
}

export type ProductAccessPage = {
  product: string
  team?: ProductTeamRef
  canManage: boolean
  mail: boolean
  operators: string[]
  members: { email: string; level: Level }[]
  teamMembers?: ProductInheritedMember[]
  knownUsers?: string[]
  knownContacts?: KnownContact[]
}

export type ProductShareInviteResponse = {
  ok?: boolean
  notice: string
  updated?: boolean
  email: string
  level: Level
  inviteLink?: string
}

export type PrefField = {
  key: string
  file: string
  kind: string
  help: string
  enum: string[] | null
  min: number
  max: number
  safety: boolean
  required: boolean
  value: string
  set: boolean
}

export type PrefsPage = Job & {
  product: string
  archived?: boolean
  archivedAt?: string
  detailed: boolean
  fields: PrefField[]
  fixed: string[]
  waiting: { name: string; key: string; value: string; by: string; why: string }[]
  soleOperator: boolean
  editableFile: string
}

export type ProjectPromotion = {
  tree: string
  commit: string
  deployer: string
  outcome: string
  class?: string
  previous?: string
  detail?: string
  at: number
}

export type ProjectBuild = {
  tree: string
  commit: string
  request?: string
  at: number
}

export type DeploymentsPage = {
  product: string
  target: string
  preview: Preview
  live: ProjectPromotion | null
  promotions: ProjectPromotion[]
  builds: ProjectBuild[]
  releases: ProductDeliveryRow[]
}

export type CICheck = {
  name: string
  verdict: string
  findings: number
  failed: string[]
}

export type CICandidate = {
  tree: string
  commit: string
  at: number
  pass: boolean
  checks: CICheck[]
  signedOff: string[]
}

export type CIWorkflowRun = {
  id: number
  name: string
  title: string
  status: string
  conclusion: string
  url: string
  branch: string
  commit: string
  event: string
  actor: string
  number: number
  createdAt: string
  updatedAt: string
}

export type CIPage = {
  product: string
  repository: string
  repositoryUrl: string
  candidates: CICandidate[]
  workflows: { available: boolean; reason: string; runs: CIWorkflowRun[] }
}

export type ProjectLogRow = {
  request: string
  title: string
  seq: number
  ts: number
  lane?: string
  role?: string
  step?: string
  kind: string
  summary: string
}

export type LogsPage = {
  product: string
  total: number
  offset: number
  limit: number
  conversation: string
  kind: string
  rows: ProjectLogRow[]
  kinds: { kind: string; count: number }[]
  conversations: { id: string; title: string; count: number }[]
}

export type ProjectEnvironment = "development" | "preview" | "production"

export type ProjectEnvVar = {
  name: string
  environments: ProjectEnvironment[]
  updatedAt: string
  updatedBy: string
}

export type EnvPage = {
  product: string
  canEdit: boolean
  environments: ProjectEnvironment[]
  maxVars: number
  maxBytes: number
  vars: ProjectEnvVar[]
}

export type ProjectStorageItem = {
  key: string
  label: string
  detail: string
  bytes: number
  files: number
  cleanable: boolean
  blocked: string
}

export type StoragePage = {
  product: string
  total: number
  partial: boolean
  diskFree: number
  diskTotal: number
  canClean: boolean
  items: ProjectStorageItem[]
  conversations: { id: string; title: string; bytes: number }[]
}

export type HarnessAvailability = {
  connected: boolean
  installed: boolean
  reason?: string
}

export type Agent = {
  harness: string
  model: string
  thinking: string
  set: boolean
  error: string
  harnesses: string[]
  models: Record<string, string[]>
  thinkingLevels: Record<string, string[]>
  availability?: Record<string, HarnessAvailability>
}

export type ModeId = "review" | "default" | "auto" | "turbo"

export type ModePage = {
  mode: ModeId
  by: string
  at: string
  canChange: boolean
  error: string
  modes: { id: ModeId; label: string; description: string }[]
}

export type CommandDecision = "allow" | "deny"

export type Approval = {
  id: string
  request: string
  lane: string
  role: string
  session?: string
  harness: string
  command: string
  cwd: string
  asked_at: string
  expires_at?: string
  canDecide: boolean
  decision?: { decision: CommandDecision; by: string; reason: string; at: string; observer: boolean }
}

export type ApprovalsPage = { pending: Approval[]; recent: Omit<Approval, "canDecide">[] }

export type ObserverStatus = "off" | "watching" | "deciding"
export type ObserverKind = "answer" | "confirm" | "build" | "approve-part" | "command" | "stuck" | "signoff" | "hold" | "release"
export type ObserverResult = "done" | "failed" | "skipped"

export type ObserverEntry = {
  at: string
  request: string
  product?: string
  kind: ObserverKind
  item: string
  options: string[] | null
  chosen: string
  text: string
  reason: string
  evidence: string[] | null
  result: ObserverResult
  error: string
  by: string
  for: string
  enabled_by: string
}

export type ObserverConversationOption = {
  id: string
  title: string
  product?: string
  state: string
  done: boolean
}

export type ObserverPage = {
  on: boolean
  by: string
  since: string
  status: ObserverStatus
  products: string[]
  conversations: string[]
  availableProducts: string[]
  availableConversations: ObserverConversationOption[]
  current: { request: string; product?: string; kind: ObserverKind; item: string } | null
  log: ObserverEntry[]
  profileReady: boolean
}

export type NodeStatus = "pending" | "running" | "done" | "sent-back" | "parked" | "stopped"

export type StageNode = {
  id: string
  role: string
  label: string
  status: NodeStatus
  detail: string
  seconds: number
  usd: number
  tokens: number
  model?: string
}

export type StepNode = {
  id: string
  role: string
  status: NodeStatus
  attempts: number
  verdict?: "pass" | "fail" | "blocked" | ""
  did?: string
  done: string[]
  notDone: string[]
  next?: string
  findings: FindingRow[]
  findingCount: number
  seconds: number
  usd: number
  tokens: number
  model?: string
  started: number
  ended: number
}

export type ReworkEdge = {
  from: string
  to: string
  kind: "fix-attempt" | "retry-token" | string
  count: number
}

export type FlowLane = {
  id: string
  title: string
  type: string
  state: string
  reason: string
  merged: boolean
  dependsOn: string[]
  parent?: string
  splitInto: string[]
  steps: StepNode[]
  rework: ReworkEdge[]
  cost: Spend
}

export type FlowGraph = {
  lastSeq: number
  active: boolean
  pre: StageNode[]
  lanes: FlowLane[]
  post: StageNode[]
}

export type FlowGraphPage = {
  id: string
  title: string
  detailed: boolean
  job: JobKind | ""
  working: boolean
  paused: Halt | null
  stopped: Halt | null
} & FlowGraph

export type SetupFlowState = "idle" | "pending" | "succeeded" | "expired" | "cancelled" | "failed"

export type SetupFlow = {
  provider: string
  state: SetupFlowState
  userCode?: string
  verificationUrl?: string
  command?: string
  message?: string
  error?: string
  startedAt?: string
  updatedAt?: string
}

export type GitHubSetupStatus = {
  installed: boolean
  connected: boolean
  login?: string
  name?: string
  repoCount?: number
  repoCountTruncated?: boolean
  error?: string
  flow?: SetupFlow
}

export type AgySetupStatus = {
  installed: boolean
  connected: boolean
  mode: "oauth" | "api_key" | "none"
  oauthPresent: boolean
  apiKeySet: boolean
  apiKeyMask?: string
  baseUrl?: string
  modelProvider?: string
  error?: string
  flow?: SetupFlow
}

export type ClaudeSetupStatus = {
  claudeInstalled: boolean
  ompInstalled: boolean
  connected: boolean
  mode: "oauth" | "api_key" | "omp" | "none"
  oauthPresent: boolean
  ompPresent: boolean
  configDir?: string
  account?: string
  apiKeySet: boolean
  apiKeyMask?: string
  error?: string
  flow?: SetupFlow
}

export type OmpSetupStatus = {
  installed: boolean
  connected: boolean
  profile: string
  authPresent: boolean
  error?: string
  flow?: SetupFlow
}

export type CloudSetupStatus = {
  enabled: boolean
  stateRepo?: string
  stateBranch?: string
  workflowRepo?: string
  workflowFile?: string
  githubOwner?: string
  askMode?: string
  agyOAuth: boolean
  workerReady: boolean
}

export type SetupStatus = {
  envFile: string
  needsSetup: boolean
  cloud?: CloudSetupStatus
  github: GitHubSetupStatus
  agy: AgySetupStatus
  omp: OmpSetupStatus
  claude: ClaudeSetupStatus
}

export type SetupTestResult = {
  provider: string
  ok: boolean
  message?: string
  error?: string
}
