import { expect, test } from "vite-plus/test"

import { ownerOf } from "@/lib/owners"

test("a step, the agent role behind it and the team flow's owner name share one owner and colour", () => {
  expect(ownerOf("analyze")).toBe(ownerOf("analyzer"))
  expect(ownerOf("analyze")).toBe(ownerOf("Tech Lead"))
  expect(ownerOf("qa")).toBe(ownerOf("QA"))
  expect(ownerOf("merge")).toBe(ownerOf("DevOps"))
  expect(ownerOf("engineer").name).toBe("Developer")
})

test("every classic check belongs to QA, so a colour means the same person in both flows", () => {
  for (const check of ["qc", "ui-check", "code-review", "deslop", "red-team"]) expect(ownerOf(check).id).toBe("qa")
  for (const ship of ["merge-policy", "merge", "deploy-dry-run", "sre"]) expect(ownerOf(ship).id).toBe("ops")
})

test("work no team member owns is the factory's own", () => {
  expect(ownerOf("orchestrator").id).toBe("factory")
  expect(ownerOf("").id).toBe("factory")
})
