export type ErrorPhase = "ask" | "confirm" | "build" | "release" | "preview" | "load"

export type ErrorGuidance = {
  title: string
  summary: string
  steps: string[]
  category: string
  suggestedLink?: { label: string; to: string }
  canRetry: boolean
  canReload?: boolean
  raw: string
}

export type ClassifyOptions = {
  status?: number
  phase?: ErrorPhase
  isOperator?: boolean
  hasDetails?: boolean
}

function defaultTitle(phase?: ErrorPhase): string {
  switch (phase) {
    case "ask":
      return "Your message could not be processed"
    case "confirm":
      return "Setup and confirmation could not finish"
    case "build":
      return "The build stopped with an error"
    case "release":
      return "The release step could not finish"
    case "preview":
      return "The preview did not start"
    case "load":
      return "This page could not be loaded"
    default:
      return "The last action did not go through"
  }
}

export function classifyError(raw: string, opts: ClassifyOptions = {}): ErrorGuidance {
  const message = raw.trim()
  const { status, phase, isOperator = false, hasDetails } = opts

  if (status === 0 || /could not be reached|failed to fetch|networkerror|network error|econnrefused/i.test(message)) {
    return {
      category: "network",
      title: "The factory could not be reached",
      summary: "The browser could not connect to the factory server.",
      steps: [
        "Check your network or Tailscale connection.",
        "Confirm the factory server (`t12 ui`) is running, then reload or try again.",
      ],
      canRetry: true,
      canReload: true,
      raw: message,
    }
  }

  if (status === 401 || /^sign in$/i.test(message)) {
    return {
      category: "auth",
      title: "Your session expired",
      summary: "You need to sign in again before continuing.",
      steps: [
        "Sign in again to refresh your session.",
        "Return to this conversation and retry the step.",
      ],
      suggestedLink: { label: "Sign in", to: "/signin" },
      canRetry: false,
      canReload: true,
      raw: message,
    }
  }

  if (status === 403 && /out of date|reload/i.test(message)) {
    return {
      category: "csrf",
      title: "This page is out of date",
      summary: "Your security token expired or changed in another tab.",
      steps: [
        "Reload this page to get a fresh session token.",
        "Try your action again.",
      ],
      canRetry: false,
      canReload: true,
      raw: message,
    }
  }

  if (status === 403 || /only an editor|only the person who accepts|only an operator|not an editor/i.test(message)) {
    return {
      category: "permission",
      title: "You do not have permission for this action",
      summary: message || "Your account role on this project does not permit this step.",
      steps: [
        "Check whether you need Editor, Acceptor, or Operator access for this step.",
        isOperator
          ? "Update your project access under People and teams if needed."
          : "Ask the conversation opener or an Operator to take this step or update your access.",
      ],
      suggestedLink: isOperator ? { label: "People and teams", to: "/access" } : undefined,
      canRetry: false,
      raw: message,
    }
  }

  if (status === 404 || /^not found$/i.test(message)) {
    return {
      category: "not-found",
      title: "Conversation or page not found",
      summary: "This conversation may have been removed or you may not have access to it.",
      steps: [
        "Check the link or return to the Conversations list.",
        "If you switched accounts recently, confirm you are signed in with the right email.",
      ],
      suggestedLink: { label: "Back to conversations", to: "/" },
      canRetry: false,
      raw: message,
    }
  }

  if (/still working on the last action|blocked by a running job|still working on this/i.test(message) || (status === 409 && /wait for it|running/i.test(message))) {
    return {
      category: "busy",
      title: "Another step is still running",
      summary: "The factory only runs one action at a time on a conversation so changes stay consistent.",
      steps: [
        "Wait for the active step in Live Activity to finish.",
        "Or use Pause / Stop below if you want to cancel it and start over.",
      ],
      canRetry: true,
      raw: message,
    }
  }

  if (/^exit status \d+$/i.test(message)) {
    return {
      category: "run-stopped",
      title: defaultTitle(phase),
      summary: "The run stopped before it finished.",
      steps:
        hasDetails === false
          ? ["No command output was captured before the run exited.", "Try again, or check the worker logs if the failure repeats."]
          : ["Open Technical details below to see what it printed.", "Try again once you have read it."],
      canRetry: true,
      raw: message,
    }
  }

  if (/project gate|is red on the base|bootstrap|not a git repository|has no .* branch|half bootstrapped|spec files were not committed/i.test(message)) {
    return {
      category: "project-gate",
      title: "Project setup or base checks failed",
      summary: "Before building, the factory runs DevOps setup and verifies that the project repository builds and passes its base checks.",
      steps: [
        "Open Technical details below to see which check failed (install, lint, build, or unit tests).",
        "Fix the failing check or branch on the project repository's staging branch (or ask an Operator to check the repo).",
        "Once fixed, click Retry below to run setup and start the build.",
      ],
      canRetry: true,
      raw: message,
    }
  }

  if (/docker|colima|cage|daemon|container/i.test(message)) {
    return {
      category: "container-runtime",
      title: "Container runtime is unavailable",
      summary: "The factory needs Docker or Colima running on the host to verify and build safely in a cage.",
      steps: [
        "Start Docker Desktop or Colima (`colima start`) on the factory host.",
        "Wait until containers are responding, then retry this step.",
      ],
      canRetry: true,
      raw: message,
    }
  }

  if (/github actions (?:worker )?job|cloud worker job|workflow run/i.test(message)) {
    return {
      category: "cloud-worker",
      title: "Cloud worker job failed",
      summary: "The background GitHub Actions worker job stopped before finishing this step.",
      steps: [
        "Open Technical details below to see the failing step and GitHub Actions run link.",
        isOperator
          ? "Check the GitHub Actions workflow logs and that GitHub and your AI tool are connected under Your connections, then retry."
          : "Ask an Operator to inspect the cloud worker logs and retry this step.",
      ],
      suggestedLink: isOperator ? { label: "Open Connections", to: "/connections" } : undefined,
      canRetry: true,
      raw: message,
    }
  }

  if (phase === "preview" && !/gh auth|authenticat|not logged in/i.test(message)) {
    return {
      category: "preview",
      title: defaultTitle(phase),
      summary: message || "The preview could not be started.",
      steps: ["Open Technical details below for the exact message.", "Try again once you have read it."],
      canRetry: true,
      raw: message,
    }
  }

  if (/github|gh auth|\bissue\b|repository/i.test(message)) {
    return {
      category: "github",
      title: "GitHub or repository error",
      summary: "The factory could not read or update the GitHub repository or attached issues.",
      steps: [
        isOperator
          ? "Check GitHub authentication in Connections and verify the repository slug and permissions."
          : "Verify the repository or issue reference, or ask an Operator to check GitHub in Connections.",
        "Retry once access is confirmed.",
      ],
      suggestedLink: isOperator ? { label: "Open Connections", to: "/connections" } : undefined,
      canRetry: true,
      raw: message,
    }
  }

  if (status === 503 && /database.*monthly plan quota/i.test(message)) {
    return { category: "database-quota", title: "Database quota reached", summary: message, steps: [], canRetry: false, raw: message }
  }

  if (
    status === 429 ||
    /agy|omp|claude|session ended|quota|rate limit|api key|not logged in|credential|unauthorized|token|model.*not|harness/i.test(message)
  ) {
    return {
      category: "ai-provider",
      title: "AI model or authentication error",
      summary: "The agent session could not complete, often due to expired login, missing API key, or model quota.",
      steps: [
        isOperator
          ? "Open Connections to check your agy or omp connection and test the provider, or switch to another model."
          : "Ask an Operator to check the model credentials or quota in Connections.",
        "Once credentials or quota are ready, retry the step.",
      ],
      suggestedLink: isOperator ? { label: "Open Connections", to: "/connections" } : undefined,
      canRetry: true,
      raw: message,
    }
  }

  if (/start gate is open|spec gate|confirm the conversation first|not been worked into the draft|name the project/i.test(message)) {
    return {
      category: "gate-open",
      title: "The plan is not ready to confirm yet",
      summary: message || "Some required details still need your input before building can start.",
      steps: [
        "Answer any open questions in the chat box below (or click Decide for me / Accept suggestions).",
        "If naming a new project, enter a lower-case slug with dashes like `bakery-blog`, then confirm.",
      ],
      canRetry: true,
      raw: message,
    }
  }

  if (status === 504 || /timed out|timeout/i.test(message)) {
    return {
      category: "timeout",
      title: "The operation timed out",
      summary: phase === "load" ? "The server took too long to load this page." : "The step took longer than the configured time limit.",
      steps: phase === "load"
        ? ["Try again. If it keeps failing, report the problem with the request reference."]
        : ["Check Technical details below to see where it stopped.", "Try running the step again. On slower machines, an Operator can increase the timeout in environment settings."],
      canRetry: true,
      raw: message,
    }
  }

  if ((status !== undefined && status >= 500) || /panic:|something went wrong|could not finish this request/i.test(message)) {
    return {
      category: "server",
      title: "Factory server error",
      summary: phase === "load" ? "The factory hit an error loading this page." : "The factory hit an error running this step.",
      steps: phase === "load"
        ? ["Try again in a moment.", "If it keeps failing, use Report a problem to include the request details."]
        : ["Try again in a moment."],
      canRetry: true,
      canReload: true,
      raw: message,
    }
  }

  return {
    category: "unknown",
    title: defaultTitle(phase),
    summary: message || "An error interrupted this step.",
    steps: [
      "Review Technical details below for the exact error message.",
      "Fix any issue mentioned above and try the action again.",
    ],
    canRetry: true,
    raw: message,
  }
}
