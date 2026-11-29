// The factory sends the browser back from GitHub with `?github=<code>`; these are the plain words for each code.

export const githubSignInUrl = "/api/signin/github"
export const githubLinkUrl = "/api/signin/github?intent=link"

const failed = "GitHub did not complete the sign-in. Please try again."

const messages: Record<string, string> = {
  denied: "You cancelled the GitHub sign-in, so nothing changed.",
  state: "That GitHub sign-in did not start here or has expired. Please try again.",
  no_email: "GitHub did not share a verified email address. Verify one in your GitHub email settings, then try again.",
  claimed: "That GitHub account is already linked to another account here.",
  other: "That account is linked to a different GitHub account. Disconnect that one in Settings first.",
  full: "Too many people are waiting for access right now. Ask an Operator to clear the list, then try again.",
  session: "Sign in first, then connect GitHub from Settings.",
  unavailable: "Sign in with GitHub is not set up on this factory.",
  failed,
  linked: "GitHub is connected. You can now sign in with it.",
  asked: "No account here uses your GitHub email yet, so an Operator has to let you in first.",
}

export type GitHubOutcome = { ok: boolean; message: string }

export function githubOutcome(code: string | null): GitHubOutcome | null {
  if (!code) return null
  return { ok: code === "linked" || code === "asked", message: messages[code] ?? failed }
}
