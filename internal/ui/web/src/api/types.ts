export type Level = "viewer" | "editor" | "client"
/** `role` is the viewer's role in the team that owns the project; it decides which view they read. */
export type ReqAccess = { editor: boolean; acceptor: boolean; run: boolean; role?: "operator" | TeamRole }

export type Session =
  | {
      signedIn: false
      mail: boolean
      environment?: string
      stateBranch?: string
      bootstrap?: boolean
      tailscale?: string
      github?: boolean
      tailscaleAutoSignIn?: boolean
      /** Whether this factory lets a person create an account with an email address (GitHub sign-up needs nothing). */
      signUp?: boolean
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
      /** "" (initials), "preset:<name>" or "blob:<sha256>". */
      avatar?: string
      tailscale?: string
      currentTailscale?: string
      csrf: string
      /** What this person may start, decided on the server by what they connected. */
      can?: Capabilities
    }

export type Capability = { allowed: boolean; reason?: string }

export type Capabilities = { startConversation: Capability; createProject: Capability }

export type LearnedItem = { id: string; text: string; at: string }

export type UserProfile = {
  displayName?: string
  role?: string
  tradeoffPriority?: string
  riskTolerance?: "careful" | "balanced" | "bold" | ""
  askStyle?: "recommend" | "options" | "rarely" | ""
  alwaysAccept?: string
  nonNegotiables?: string
  observerMayAnswer?: string
  observerMustWait?: string
  generalContext?: string
  learned?: LearnedItem[]
  dismissed?: string[]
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
    learned: number
  }
}

export type LearnedSuggestion = { id: string; text: string; request?: string }

export type LearnedPage = {
  confirmed: LearnedItem[]
  suggestions: LearnedSuggestion[]
  answers: number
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
  connectedProject?: string
}

export type GitHubReposResponse = {
  authenticated: boolean
  error?: string
  repos: GitHubRepo[]
}

export type GitHubOwnersResponse = {
  login: string
  /** False when the GitHub App is not installed on the person's own account on all repositories. */
  login_ready: boolean
  /** The App's install page; "" when the factory cannot name the App. */
  install_url: string
  orgs: string[]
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
  kind: "needs" | "testing" | "access"
  request: string
  title: string
  what: string
  read: boolean
  /** A request to join a team: the team, who asks, and the check code to compare with them. */
  team?: string
  email?: string
  code?: string
}

export type ArchivedProject = {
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

export type ProjectTeamRef = {
  slug: string
  name: string
}

/** Owner, member and viewer are the factory's people; a client pays and asks the team to deliver. */
export type TeamRole = "owner" | "member" | "viewer" | "client"

export type TeamSummary = {
  slug: string
  name: string
  description?: string
  /** The team's picture, like a person's avatar. */
  icon?: string
  role: string
  canManage: boolean
  memberCount: number
  projectCount: number
  projects: string[]
}

/** Someone asking to join the team; admins compare the code with the person before they answer. */
export type TeamRequest = { email: string; name?: string; handle?: string; code: string; created: number }

/** What a person sees when they open a team they are not on. */
export type TeamAskPage = { slug: string; name: string; description?: string; state: "none" | "asked"; code?: string; created?: number }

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
  icon?: string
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
  avatar?: string
  displayName?: string
  created: number
  operator: boolean
  hasPassword: boolean
  tailscale?: string
  githubEnabled?: boolean
  githubLogin?: string
  githubLinked?: number
  currentTailscale?: string
  otherSessions: number
  teams: AccountTeam[]
  projects: AccountProject[]
  deleteBlockers: string[]
}

export type TeamProjectRow = {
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
  icon?: string
  created: number
  createdBy?: string
  role: string
  canManage: boolean
  mail: boolean
  members: TeamMemberView[]
  projects: TeamProjectRow[]
  availableProjects: string[]
  /** People asking to join; only admins get them. */
  requests?: TeamRequest[]
  teamRoles: TeamRoleStat[]
  contributors: ContributorStat[]
  spend: Spend
  totalRequests: number
  released: number
  criteriaMet: number
  criteriaTotal: number
  knownContacts?: KnownContact[]
}

export type ProjectInheritedMember = {
  email: string
  role: string
  level: string
}

export type HomeRequest = {
  id: string
  title: string
  fullTitle: string
  project: string
  /** Temporary project name while `project` is empty: the conversation starts a new project that is not created yet. */
  draftProject?: string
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
  /** It waited on a person for longer than its project's limit: `now` says so and it is not counted as waiting on you. */
  waitPaused?: boolean
}

export type Home = {
  requests: HomeRequest[]
  archivedRequests?: HomeRequest[]
  projects: string[]
  projectRepos?: Record<string, string>
  projectTeams?: Record<string, string>
  projectMaxIssues?: Record<string, number>
  maxIssues?: number
  seen: string[]
  teams?: TeamSummary[]
  inbox: InboxItem[]
  testing: string[]
  notifications?: NotificationItem[]
  archivedProjects?: ArchivedProject[]
  projectStats: { name: string; repository?: string; requests: number; active: number; level: "viewer" | "editor" | "client" | "operator"; healthy: boolean; diagnostic?: string }[]
}

export type CreateProjectResponse = {
  ok: boolean
  project: {
    name: string
    repository?: string
    defaultBranch: string
    stagingBranch: string
    adopted?: boolean
    created?: boolean
    projectType: string
    stack?: string
  }
}

export type ProjectsPage = {
  seen: string[]
}

export type AccessPage = {
  users: { email: string; operator: boolean; hasPassword: boolean; tailscale?: string }[]
  teams: { project: string; members: { email: string; level: Level }[] }[]
  projects: string[]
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
  hash?: string
  prev?: string
}
export type InboxItem = { request: string; title: string; what: string; kind: "part" | "signoff"; lane: string }
export type Task = { lane: string; title: string; state: string; reason: string; resumable: boolean }
/** The history behind one cell: how many attempts the step took and how often a later step sent the part back to it. */
export type CellRun = { attempts: number; sentBack?: number; sentBackBy?: string[] }
export type Lane = Task & { cells: StepCell[]; runs?: CellRun[] }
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
  project: string
  draftProject?: string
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
  /** The conversation waited on a person for longer than its project's limit: `now` says so, pages stop polling, and it is not counted as waiting on you. */
  waitPaused?: boolean
}
export type Job = { busy: boolean; failed: string }
export type Preview = { running: boolean; url: string; other: string; failed: string }

/** The project's free test site on the internet ("Try it online"): one state. `url` is set only while it is live, `remainingSeconds` is the time left when it was read. */
export type TrySite = {
  state: "none" | "building" | "live" | "expired" | "refused" | "failed"
  url?: string
  expiresAt?: string
  remainingSeconds?: number
  reason?: string
  provider?: string
  /** When the latest attempt was made. */
  at?: string
  busy: boolean
  canPublish: boolean
  ttlMinutes: number
}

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

/** Where a conversation's dollar figure comes from: priced from recorded agent spans, taken from role reports, or not reported by the tools that ran. */
export type CostSource = "priced" | "reported" | "unreported"

export type OverviewPage = PageBase &
  Job & {
    steps: string[]
    /** The team member who does each step, when the conversation runs as a team. */
    owners?: Record<string, string>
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
    costSource: CostSource
  }

export type ProgressPage = PageBase &
  Job & {
    steps: string[]
    /** The team member who does each step, when the conversation runs as a team. */
    owners?: Record<string, string>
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
  projectType?: string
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

export type GitHubBoardView = {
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
      /** Factory messages: whole seconds from the person's message it answers to the reply; absent when unknown. */
      took?: number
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
    githubBoard?: GitHubBoardView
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
    trySite?: TrySite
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

export type ProjectDeliveryRow = {
  request: string
  title: string
  by?: string
  at: number
  promotion?: string
}

export type ProjectUsageRow = {
  project: string
  requests: number
  released: number
  tokens: number
  usd: number
  seconds: number
}

export type ScorecardPage = {
  days: number
  detailed: boolean
  database?: { todayBytes: number; monthBytes: number; monthLimitBytes: number; todayCalls: number }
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
  projects?: ProjectUsageRow[]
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

export type ProjectRepository = {
  slug?: string
  url?: string
  defaultBranch?: string
  stagingBranch?: string
  projectType?: string
  stack?: string
  healthy: boolean
  diagnostic?: string
}

export type ProjectPage = {
  project: string
  team?: ProjectTeamRef
  archived?: boolean
  archivedAt?: string
  level: "viewer" | "editor" | "client" | "operator"
  /** The viewer's role in the team that owns the project; it decides which view they read. */
  role?: "operator" | TeamRole
  canStart: boolean
  canManageAccess: boolean
  memberCount: number
  repository: ProjectRepository
  active: {
    conversations: number
    building: number
    needsYou: number
    approvals: number
  }
  inbox: InboxItem[]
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
    delivered: ProjectDeliveryRow[]
  }
  observer: {
    on: boolean
    watching: boolean
    watchingProject: boolean
    conversations: string[]
    status: ObserverStatus
    current: { request: string; project?: string; kind: ObserverKind; item: string } | null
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
    waitPaused?: boolean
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
  costNotReported: number
}

export type ProjectAccessPage = {
  project: string
  team?: ProjectTeamRef
  canManage: boolean
  mail: boolean
  operators: string[]
  members: { email: string; level: Level }[]
  teamMembers?: ProjectInheritedMember[]
  knownUsers?: string[]
  knownContacts?: KnownContact[]
}

export type ProjectShareInviteResponse = {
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
  project: string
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
  /** Where a real deploy went live. */
  url?: string
  at: number
}

export type ProjectBuild = {
  tree: string
  commit: string
  request?: string
  at: number
}

export type DeploymentsPage = {
  project: string
  target: string
  /** The viewer connected a hosting account, so their releases deploy for real. */
  connected: boolean
  trySite?: TrySite
  preview: Preview
  live: ProjectPromotion | null
  promotions: ProjectPromotion[]
  builds: ProjectBuild[]
  releases: ProjectDeliveryRow[]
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
  project: string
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
  project: string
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
  project: string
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
  project: string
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
  project?: string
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
  project?: string
  state: string
  done: boolean
}

export type ObserverPage = {
  on: boolean
  by: string
  since: string
  status: ObserverStatus
  projects: string[]
  conversations: string[]
  availableProjects: string[]
  availableConversations: ObserverConversationOption[]
  current: { request: string; project?: string; kind: ObserverKind; item: string } | null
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
  steps: string[]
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
}

export type SetupTestResult = {
  provider: string
  ok: boolean
  message?: string
  error?: string
}

export type BoardColumnId = "backlog" | "implement" | "verify" | "done"

export type BoardAutomation = {
  key: string
  label: string
  icon: string
  enabled: boolean
  available: boolean
  reason?: string
  lastRun?: number
  lastNote?: string
  updatedBy?: string
}

export type BoardGitHubRef = {
  repository: string
  number: number
  url: string
}

/** What the factory's run behind a card asks of the viewer; empty when nothing does. */
export type BoardNeed = "reply" | "ok" | "build" | "retry" | "signoff"

export type BoardPartState = "idle" | "run" | "pass" | "ok" | "fail"

/** The factory's run behind a card: where its conversation stands, what it says it is doing, what it needs from the viewer. */
export type BoardRun = {
  /** 0 Ask, 1 Confirm, 2 Run, 3 Release, 4 released. */
  stage: number
  words: string
  running: boolean
  needs?: BoardNeed
  stuck?: boolean
  /** It waited on a person for longer than its limit: `words` say so and nothing is asked of the viewer. */
  waitPaused?: boolean
  parts: BoardPartState[]
}

export type BoardCard = {
  id: string
  number: number
  title: string
  excerpt: string
  column: BoardColumnId
  confidence: number
  assignee: string
  labels: string[]
  createdAt: number
  updatedAt: number
  github?: BoardGitHubRef
  requestId?: string
  prUrl?: string
  syncError?: string
  createdBy?: string
  /** The viewer filed this card or opened the conversation working on it. */
  mine?: boolean
  run?: BoardRun
  /** The factory opened this issue itself; `lane` is the lane of its plan the issue stands for. */
  factory?: boolean
  lane?: string
  /** A person handed this card to the factory and it has not collected it yet. */
  ready?: boolean
}

export type BoardColumn = {
  id: BoardColumnId
  name: string
  automations: BoardAutomation[]
  cards: BoardCard[]
}

export type BoardAssignee = {
  id: string
  name: string
  kind: "person" | "agent"
}

export type BoardSync = {
  enabled: boolean
  lastSyncedAt?: number
  error?: string
  retryAfter?: number
}

export type BoardPage = {
  project: string
  repository: string
  repositoryUrl: string
  /** An Editor of the project: runs the factory from the board. */
  canEdit: boolean
  /** Files tickets and comments: Editors and the team's clients. */
  canCreate?: boolean
  /** The viewer's role in the team that owns the project. */
  role?: string
  /** The layout that follows from the role. */
  view?: "client" | "factory"
  viewer: string
  total: number
  columns: BoardColumn[]
  assignees: BoardAssignee[]
  labels: string[]
  sync: BoardSync
  confidenceFormula: string
}

export type BoardCheck = {
  name: string
  state: string
  url?: string
}

export type BoardHistoryRow = {
  at: number
  by: string
  action: string
  summary: string
}

export type BoardImage = { name: string; url: string; mimeType: string; bytes: number }

export type BoardComment = { id: string; by: string; at: number; text: string; mirrored: boolean }

export type BoardTicketKind = "feedback" | "bug" | "feature"

export type BoardIssuePage = {
  project: string
  canEdit: boolean
  canCreate?: boolean
  card: BoardCard
  body: string
  images?: BoardImage[]
  comments?: BoardComment[]
  conversation?: { id: string; title: string; state: string; running: boolean; tasksDone: number; tasksTotal: number; criteriaMet: number; criteriaTotal: number }
  pullRequest?: { number: number; url: string; state: string; merged: boolean; draft: boolean; checksPassed: number; checksTotal: number; checks: BoardCheck[] }
  confidenceParts: { name: string; points: number; max: number; note: string }[]
  history: BoardHistoryRow[]
}

export type TimelineSpan = {
  id: string
  role: string
  lane: string
  mode: string
  harness: string
  model: string
  run: string
  startMs: number
  endMs: number | null
  tokensIn: number
  tokensOut: number
  cacheRead: number
  cacheWrite: number
  costUsd: number
  costSource: string
  toolCalls: number
  toolFailures: number
  exit: string
  error: string
}

export type TimelineWait = {
  id: string
  kind: string
  waitingOn: string
  lane: string
  startMs: number
  endMs: number | null
}

export type MetricTotals = {
  spans: number
  conversations: number
  seconds: number
  waitSeconds: number
  tokensIn: number
  tokensOut: number
  cacheRead: number
  cacheWrite: number
  costUsd: number
  toolCalls: number
  toolFailures: number
}

export type TimelinePage = {
  conversation: string
  project: string
  startMs: number | null
  endMs: number | null
  /** When the server read this page; the clock that running bars are measured against. */
  asOfMs: number
  running: boolean
  spans: TimelineSpan[]
  waits: TimelineWait[]
  totals: MetricTotals
}

export type MetricGroup = {
  key: string
  spans: number
  seconds: number
  tokens: number
  costUsd: number
  toolCalls: number
  toolFailures: number
}

export type PhaseTime = {
  phase: string
  seconds: number
  spans: number
}

export type SloppinessPoint = {
  day: string
  value: number
  n: number
}

export type SloppinessMetric = {
  scope: string
  metric: string
  title: string
  unit: string
  direction: string
  limit: number
  definition: string
  latest: number | null
  previous: number | null
  samples: number
  breaches: number
  points: SloppinessPoint[]
}

export type SloppinessOffence = {
  scope: string
  metric: string
  title: string
  unit: string
  value: number
  limit: number
}

export type SloppinessOffender = {
  conversation: string
  title: string
  project: string
  observedMs: number
  breaches: number
  offences: SloppinessOffence[]
}

export type SloppinessPage = {
  scope: string
  project: string
  range: string
  fromMs: number
  toMs: number
  samples: number
  metrics: SloppinessMetric[]
  offenders: SloppinessOffender[]
}

export type ProjectMetricsPage = {
  project: string
  range: string
  fromMs: number
  toMs: number
  totals: MetricTotals
  byRole: MetricGroup[]
  byHarness: MetricGroup[]
  byModel: MetricGroup[]
  byMode: MetricGroup[]
  phases: PhaseTime[]
  sloppiness: SloppinessMetric[]
}

export type ConnectionKind = "github" | "agy" | "omp" | "cloudflare" | "vercel"

export type ConnectionPart = { field: string; title: string }

export type ConnectionView = {
  kind: ConnectionKind
  name: string
  connected: boolean
  label?: string
  provides?: ConnectionPart[]
  updatedAt?: string
  expiresAt?: string
  lastUsedAt?: string
  reconnect?: boolean
  /** Whose entitlement agy runs on: "Personal Google account", "Google Cloud project my-proj (global)" or "Gemini API key". */
  licence?: string
}

export type ConnectionTestResult = { field: string; title: string; ok: boolean; verified: boolean; message: string }

export type ConnectionsPage = {
  connections: ConnectionView[]
  githubSignIn: boolean
  sealing: boolean
  shared: boolean
  /** An Operator or an Editor of a project: the people who may connect a hosting account. */
  canDeploy: boolean
}

/** The people the viewer shares a team with, and themselves: whose picture and handle they may show anywhere. */
export type PersonView = { email: string; handle?: string; avatar?: string }
export type PeoplePage = { people: PersonView[] }

/** Whether a handle can be claimed, answered while the person types it. */
export type HandleCheck = { handle: string; ok: boolean; reason?: string; suggestion?: string }

/** What a person did, as the viewer may see it: GET /api/people/{handle}/activity and /api/t/{team}/activity. */
export type ActivityKind = "conversation" | "answer" | "plan" | "signoff" | "release" | "ticket" | "comment"
/** Counts per kind; a kind with no actions is left out. */
export type ActivityKinds = {
  conversation?: number
  answer?: number
  plan?: number
  signoff?: number
  release?: number
  ticket?: number
  comment?: number
}
export type ActivityDay = { date: string; count: number; level: 0 | 1 | 2 | 3 | 4; kinds: ActivityKinds }
export type ActivityItem = { date: string; at: string; kind: ActivityKind; count: number; project?: string; ref?: string; title?: string }
export type ActivityPage = {
  handle: string
  /** The calendar year shown, or 0 for the last 52 weeks. */
  year: number
  /** First and last day (UTC dates, YYYY-MM-DD) of the heat map. */
  start: string
  end: string
  total: number
  max: number
  /** Only days with activity. */
  days: ActivityDay[]
  kinds: ActivityKinds
  years: number[]
  feed: ActivityItem[]
  feedHasMore: boolean
}

/** A person's page: GET /api/people/{handle}; `me` is the viewer. */
export type PersonTeam = { slug: string; name: string; icon?: string; role: TeamRole }
export type PinnedProject = { name: string; repository?: string; team?: string }
export type PersonProfile = {
  handle: string
  name: string
  email?: string
  avatar?: string
  bio: string
  joined?: string
  self: boolean
  teams: PersonTeam[]
  pinned: PinnedProject[]
  /** Projects the person may pin; only on their own page. */
  pinnable?: string[]
  limits: { bio: number; pinned: number }
}
