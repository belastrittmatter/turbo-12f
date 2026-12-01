/** The team member who owns a step or agent role, with the colour that marks their work on every chart. Classic
 * conversations use the same owners: each classic check belongs to the member whose work it is (Tests, Screens,
 * Review, Tidy and Security to QA), so a colour means the same person in both flows. The names match the Go flow
 * owners (internal/orchestrator/flow.go). */
export type OwnerId = "po" | "lead" | "dev" | "qa" | "ops" | "factory"

export type Owner = {
  id: OwnerId
  name: string
  /** Background swatch: dots, bars, legend keys. */
  bg: string
  /** Text and icon colour. */
  text: string
  /** SVG fill. */
  fill: string
  /** 1px frame of a node, in the member's colour. Fade it with opacity, not a second token. */
  border: string
}

export const owners: Record<OwnerId, Owner> = {
  po: { id: "po", name: "Product Owner", bg: "bg-role-po", text: "text-role-po", fill: "fill-role-po", border: "border-role-po" },
  lead: { id: "lead", name: "Tech Lead", bg: "bg-role-lead", text: "text-role-lead", fill: "fill-role-lead", border: "border-role-lead" },
  dev: { id: "dev", name: "Developer", bg: "bg-role-dev", text: "text-role-dev", fill: "fill-role-dev", border: "border-role-dev" },
  qa: { id: "qa", name: "QA", bg: "bg-role-qa", text: "text-role-qa", fill: "fill-role-qa", border: "border-role-qa" },
  ops: { id: "ops", name: "DevOps", bg: "bg-role-ops", text: "text-role-ops", fill: "fill-role-ops", border: "border-role-ops" },
  factory: { id: "factory", name: "Factory", bg: "bg-muted-foreground", text: "text-muted-foreground", fill: "fill-muted-foreground", border: "border-muted-foreground" },
}

/** Team order: who works first. */
export const ownerOrder: OwnerId[] = ["po", "lead", "dev", "qa", "ops", "factory"]

const byId: Record<string, OwnerId> = {
  "context-creator": "po",
  context: "po",
  analyze: "lead",
  analyzer: "lead",
  strategist: "lead",
  engineer: "dev",
  qa: "qa",
  qc: "qa",
  static: "qa",
  "ui-check": "qa",
  "code-review": "qa",
  deslop: "qa",
  "red-team": "qa",
  bugbash: "qa",
  e2e: "qa",
  "merge-policy": "ops",
  merge: "ops",
  "deploy-dry-run": "ops",
  sre: "ops",
  release: "ops",
  live: "ops",
  devops: "ops",
  bootstrap: "ops",
  "install-deps": "ops",
}

const byName = new Map(Object.values(owners).map((o) => [o.name, o.id]))

/** The owner of a step id, an agent role or a Go owner name ("Tech Lead"). Anything else, such as the orchestrator,
 * is the factory itself. */
export function ownerOf(id: string): Owner {
  return owners[byId[id] ?? byName.get(id) ?? "factory"]
}
