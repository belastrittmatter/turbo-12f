import { expect, test } from "vite-plus/test"

import { cloudHeadline, localHeadline } from "@/components/account/connections/headline"

test("GitHub plus an AI tool is ready and asks for nothing", () => {
  expect(localHeadline({ github: true, tools: ["agy", "omp"], broken: [] })).toEqual({
    headline: "GitHub, agy and omp are connected",
    sub: "You can run conversations. Connect another AI tool if you want a second option.",
    attention: "none",
  })
})

test("without an AI tool the headline asks for one, even when GitHub is connected", () => {
  const h = localHeadline({ github: true, tools: [], broken: [] })
  expect(h.headline).toBe("Connect an AI tool to run conversations")
  expect(h.attention).toBe("needs-you")
})

test("without GitHub the headline names the tools that already work", () => {
  const h = localHeadline({ github: false, tools: ["Claude Code"], broken: [] })
  expect(h.headline).toBe("Connect GitHub so projects can use your repositories")
  expect(h.sub).toBe("Claude Code can already run conversations.")
})

test("a broken connection turns the headline red and is named", () => {
  const h = localHeadline({ github: true, tools: ["agy"], broken: ["agy"] })
  expect(h.attention).toBe("failed")
  expect(h.sub).toBe("agy needs attention.")
})

test("nothing connected says so", () => {
  expect(localHeadline({ github: false, tools: [], broken: [] }).headline).toBe("Nothing is connected yet")
})

test("cloud checks count in the sentence", () => {
  expect(cloudHeadline({ ready: 3, total: 4, allReady: false }).sub).toMatch(/^3 of 4 checks pass/)
  expect(cloudHeadline({ ready: 4, total: 4, allReady: true }).attention).toBe("none")
})
