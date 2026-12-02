import type { ConversationTurn } from "@/hooks/use-docs-chat";

export interface WorkspacePromptGroup {
  readonly id: string;
  readonly topic: string;
  readonly prompt: string;
  readonly description: string;
}

const PAGE_LABELS: Readonly<Record<string, string>> = {
  index: "Docs overview",
  "getting-started/how-it-works": "How turbo-12f works",
  "getting-started/installation": "Install turbo-12f",
  "getting-started/first-request": "Build your first project",
  "getting-started/hosting-ui": "Host the web app",
  "fundamentals/pipeline": "The 4-stage pipeline",
  "fundamentals/safety-and-gates": "Safety and gates",
  "fundamentals/autonomy-and-people": "Autonomy and human sign-off",
  "architecture/overview": "System overview",
  "architecture/request-lifecycle": "Request lifecycle",
  "architecture/roles": "Agent roles",
  "architecture/context-and-specs": "Context and specs",
  "architecture/roles-planning-and-build": "Planning and build roles",
  "architecture/roles-quality-and-security": "Quality and security roles",
  "architecture/roles-delivery-and-observer": "Delivery and Observer",
  "architecture/record-and-evidence": "Record and evidence",
  "architecture/sandbox-and-harnesses": "Sandbox and harnesses",
  "architecture/release-and-sre": "Release and SRE",
  "architecture/ui-and-access": "UI and access",
  "reference/cli": "CLI reference",
  "reference/configuration": "Configuration",
  "reference/state-home": "State home layout",
  "reference/catalogues": "Catalogues and templates",
  "reference/ui-api": "UI HTTP API",
  "reference/glossary": "Glossary",
  "reference/llms-and-agents": "LLMs and agents",
  "development/contributing": "Contributing",
  "development/extending": "Extend the factory",
  "development/adrs": "Architecture decisions",
  "development/troubleshooting": "Troubleshooting",
};

const DEFAULT_STARTER_PROMPTS: readonly string[] = [
  "How do I start t12 ui?",
  "How does the request lifecycle work?",
  "What config keys set T12_MODEL?",
];

const SECTION_STARTER_PROMPTS: Readonly<Record<string, readonly string[]>> = {
  "getting-started": [
    "What does scripts/setup.sh install and verify?",
    "How do I confirm a request and launch t12 run?",
    "How does t12 ui authenticate operators on localhost vs Tailscale?",
  ],
  fundamentals: [
    "Which checks are deterministic vs agent-driven?",
    "What changes between the review, default, auto, and turbo autonomy levels?",
    "What requires explicit human sign-off before merging to main?",
  ],
  architecture: [
    "How does the Tech Lead split a spec into parts, and what does the Strategist do in the classic flow?",
    "Which binaries stay offline and how does t12-cage isolate runs?",
    "How does release bisection handle a failing staging check?",
  ],
  reference: [
    "Which environment variables control T12_HARNESS and T12_MODEL?",
    "What lives in Postgres and what stays in the state home?",
    "How do /llms.txt, /llms-full.txt, and /agents.md differ?",
  ],
  development: [
    "How do I rebuild t12 safely while a request is running?",
    "What unit suites must pass after editing prompts or skills?",
    "How do I add a new CLI verb or UI action end-to-end?",
  ],
};

export const WORKSPACE_PROMPT_GROUPS: readonly WorkspacePromptGroup[] = [
  {
    id: "getting-started",
    topic: "First run",
    prompt: "Walk me through ask, confirm, run, and release sign-off for a new project.",
    description: "End-to-end workflow from intake questions to staging checks.",
  },
  {
    id: "architecture",
    topic: "Orchestration & safety",
    prompt: "How do t12-cage, deterministic gates, and hash-chained logs enforce safety?",
    description: "Sandboxes, Landlock flags, and immutable request records.",
  },
  {
    id: "configuration",
    topic: "Config & CLI",
    prompt: "Which env vars configure T12_HARNESS, T12_MODEL, and per-role overrides?",
    description: "Environment variables, profiles, and CLI precedence.",
  },
  {
    id: "troubleshooting",
    topic: "Troubleshooting & agents",
    prompt: "Why does a blocked lane stop and how should coding agents use llms.txt?",
    description: "Recovery ladders, pause reasons, and machine-readable docs.",
  },
];

function extractDocsSlug(pathname: string | null): string | null {
  if (!pathname) {
    return null;
  }
  const normalized = pathname.trim().split(/[?#]/)[0]?.replace(/\/+$/, "") ?? "";
  if (normalized === "/docs") {
    return "index";
  }
  if (normalized.startsWith("/docs/")) {
    return normalized.slice("/docs/".length) || "index";
  }
  return null;
}

export function getPageContextLabel(pathname: string | null): string | null {
  const slug = extractDocsSlug(pathname);
  if (!slug) {
    return null;
  }
  const known = PAGE_LABELS[slug];
  if (known) {
    return known;
  }
  const leaf = slug.split("/").pop() ?? "";
  if (!leaf) {
    return null;
  }
  return leaf
    .split("-")
    .map((word) => (word.length > 0 ? word[0].toUpperCase() + word.slice(1) : word))
    .join(" ");
}

export function getStarterPrompts(pathname: string | null): readonly string[] {
  const slug = extractDocsSlug(pathname);
  if (!slug || slug === "index") {
    return DEFAULT_STARTER_PROMPTS;
  }
  const section = slug.split("/")[0] ?? "";
  return SECTION_STARTER_PROMPTS[section] ?? DEFAULT_STARTER_PROMPTS;
}

export function buildTranscriptMarkdown(turns: readonly ConversationTurn[]): string {
  if (turns.length === 0) {
    return "";
  }
  return turns
    .map((turn) => {
      const parts: string[] = [`## ${turn.question}`, "", turn.reply.answer.trim()];
      if (turn.reply.citations.length > 0) {
        parts.push("", "### Sources", "");
        for (const citation of turn.reply.citations) {
          const label = citation.heading.trim() || citation.url;
          parts.push(`- [${label}](${citation.url})`);
        }
      }
      return parts.join("\n");
    })
    .join("\n\n---\n\n");
}
