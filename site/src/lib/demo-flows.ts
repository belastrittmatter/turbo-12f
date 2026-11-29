export type Option = { label: string; value: string; recommended?: boolean; swatch?: [string, string, string] }
export type MustHave = "users" | "pages" | "look" | "out"
export type Question = { must: MustHave; text: string; kind: "single" | "multi"; options: Option[] }
export type SpecRow = { label: string; value: string }
export type Flow = { id: string; label: string; request: string; goal: string; journey: string; questions: Question[]; lanes?: string[] }

export const mustLabels: Record<MustHave, string> = { users: "Users", pages: "Pages and screens", look: "Look and feel", out: "Out of scope" }

const palettes: Option[] = [
  { label: "Warm and editorial", value: "Warm cream paper, espresso ink, terracotta accent, serif headings", swatch: ["#D97706", "#FCF8F2", "#292524"] },
  { label: "Crisp and minimal", value: "White surface, slate ink, cobalt accent, plain sans-serif", recommended: true, swatch: ["#2563EB", "#FFFFFF", "#0F172A"] },
  { label: "Bold and dark", value: "Deep charcoal surface, white text, emerald accent", swatch: ["#10B981", "#09090B", "#FAFAFA"] },
]

export const examples: Flow[] = [
  {
    id: "bakery",
    label: "A blog for my bakery",
    request: "I want a blog for my bakery",
    goal: "A blog where the bakery shares recipes and news",
    journey: "A visitor opens the home page, picks a post from the list and reads it",
    questions: [
      {
        must: "users",
        text: "Who will read the blog, and who will write it?",
        kind: "single",
        options: [
          { label: "Customers read, I write", value: "Customers read; the owner writes", recommended: true },
          { label: "Customers read, my team writes", value: "Customers read; a small team writes" },
          { label: "Only me, for now", value: "Only the owner, as a private notebook" },
        ],
      },
      {
        must: "pages",
        text: "Which pages should it have?",
        kind: "multi",
        options: [
          { label: "Home with latest posts", value: "Home with latest posts", recommended: true },
          { label: "Post page", value: "Post page", recommended: true },
          { label: "About the bakery", value: "About the bakery" },
          { label: "Contact and opening hours", value: "Contact and opening hours" },
        ],
      },
      { must: "look", text: "What should it feel like?", kind: "single", options: palettes },
      {
        must: "out",
        text: "What is out of scope for now?",
        kind: "multi",
        options: [
          { label: "Online ordering and payments", value: "Online ordering and payments", recommended: true },
          { label: "Comments from readers", value: "Comments from readers" },
          { label: "Newsletter sign-ups", value: "Newsletter sign-ups" },
        ],
      },
    ],
  },
  {
    id: "tags",
    label: "Add tags to my bakery blog",
    request: "Add category tags to my bakery blog",
    goal: "Posts carry category tags that readers can click to filter the list",
    journey: "A reader taps a tag and sees only the posts that carry it",
    lanes: ["Shared layout", "Tag filter", "Tag picker"],
    questions: [
      {
        must: "users",
        text: "Who filters posts by tag?",
        kind: "single",
        options: [
          { label: "Readers", value: "Readers of the blog", recommended: true },
          { label: "The author, in the editor", value: "The author, while managing posts" },
          { label: "Both", value: "Readers and the author" },
        ],
      },
      {
        must: "pages",
        text: "Where should tags appear?",
        kind: "multi",
        options: [
          { label: "Post list", value: "Post list", recommended: true },
          { label: "Post page", value: "Post page", recommended: true },
          { label: "Sidebar", value: "Sidebar" },
        ],
      },
      {
        must: "look",
        text: "How should a tag look?",
        kind: "single",
        options: [
          { label: "Soft pill in the same palette", value: "Soft pill in the existing palette", recommended: true },
          { label: "Outlined label", value: "Outlined label with a thin border" },
          { label: "Plain text link", value: "Plain text link" },
        ],
      },
      {
        must: "out",
        text: "What stays out of this change?",
        kind: "multi",
        options: [
          { label: "Renaming existing posts", value: "Renaming existing posts", recommended: true },
          { label: "New user roles", value: "New user roles" },
          { label: "Search", value: "Search across posts" },
        ],
      },
    ],
  },
  {
    id: "yoga",
    label: "Bookings for my yoga studio",
    request: "A booking page for my yoga studio",
    goal: "A page where people book a place in a yoga class",
    journey: "A visitor picks a class on the schedule, fills in the booking form and sees a confirmation",
    questions: [
      {
        must: "users",
        text: "Who books a class?",
        kind: "single",
        options: [
          { label: "Anyone, no account", value: "Anyone, without an account", recommended: true },
          { label: "Signed-in members", value: "Signed-in members only" },
          { label: "Members and drop-ins", value: "Members and drop-in visitors" },
        ],
      },
      {
        must: "pages",
        text: "Which screens does it need?",
        kind: "multi",
        options: [
          { label: "Class schedule", value: "Class schedule", recommended: true },
          { label: "Booking form", value: "Booking form", recommended: true },
          { label: "Confirmation", value: "Confirmation" },
          { label: "Cancel a booking", value: "Cancel a booking" },
        ],
      },
      { must: "look", text: "What should it feel like?", kind: "single", options: palettes },
      {
        must: "out",
        text: "What is out of scope for now?",
        kind: "multi",
        options: [
          { label: "Online payments", value: "Online payments", recommended: true },
          { label: "Waiting lists", value: "Waiting lists" },
          { label: "Instructor accounts", value: "Instructor accounts" },
        ],
      },
    ],
  },
]

export function freeTextFlow(request: string): Flow {
  const trimmed = request.trim().replace(/\s+/g, " ")
  return {
    id: "free",
    label: "Your request",
    request: trimmed,
    goal: trimmed,
    journey: "A visitor opens the main page, finds what they need and completes the main task from start to finish",
    questions: [
      {
        must: "users",
        text: "Who will use it?",
        kind: "single",
        options: [
          { label: "Public visitors and one owner", value: "Public visitors, with one owner managing content", recommended: true },
          { label: "A team in a shared workspace", value: "Signed-in team members in a shared workspace" },
          { label: "Just me", value: "Only me" },
        ],
      },
      {
        must: "pages",
        text: "Which pages or screens does it need?",
        kind: "multi",
        options: [
          { label: "Home overview", value: "Home overview", recommended: true },
          { label: "Main workspace", value: "Main workspace", recommended: true },
          { label: "Detail view", value: "Detail view" },
          { label: "Settings", value: "Settings" },
        ],
      },
      { must: "look", text: "What should it feel like?", kind: "single", options: palettes },
      {
        must: "out",
        text: "What is out of scope for now?",
        kind: "multi",
        options: [
          { label: "Online payments and billing", value: "Online payments and billing", recommended: true },
          { label: "Native mobile apps", value: "Native mobile apps" },
          { label: "Multi-tenant admin roles", value: "Multi-tenant admin roles" },
        ],
      },
    ],
  }
}

export function specRows(flow: Flow, answers: string[]): SpecRow[] {
  const by = Object.fromEntries(flow.questions.map((q, i) => [q.must, answers[i] ?? ""])) as Record<MustHave, string>
  return [
    { label: "Goal", value: flow.goal },
    { label: "Users", value: by.users },
    { label: "Pages", value: by.pages },
    { label: "Core journey", value: flow.journey },
    { label: "Look", value: by.look },
    { label: "Out of scope", value: by.out },
  ]
}

export function lanesFor(flow: Flow, answers: string[]): string[] {
  if (flow.lanes) return flow.lanes
  const idx = flow.questions.findIndex((q) => q.must === "pages")
  const picked = (answers[idx] ?? "").split("; ").filter(Boolean).slice(0, 2)
  return ["Shared layout", ...(picked.length ? picked : ["Main page"])]
}
