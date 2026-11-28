import { expect, test } from "vite-plus/test"

import type { FlowGraph, FlowLane, StageNode, StepNode } from "@/api/types"
import { layoutFlowGraph, computeFocusBox } from "@/lib/flow-layout"

const ALL_STEPS = ["analyze", "engineer", "qc", "ui-check", "deslop", "red-team", "code-review", "merge-policy", "merge", "deploy-dry-run", "sre"]

function mkStep(id: string, status: StepNode["status"] = "pending"): StepNode {
  return {
    id,
    role: id,
    status,
    attempts: status === "pending" ? 0 : 1,
    done: [],
    notDone: [],
    findings: [],
    findingCount: 0,
    seconds: 0,
    usd: 0,
    tokens: 0,
    started: 0,
    ended: 0,
  }
}

function mkStage(id: string, status: StageNode["status"] = "pending"): StageNode {
  return { id, role: id, label: id, status, detail: "", seconds: 0, usd: 0, tokens: 0 }
}

function mkLane(id: string, opts: Partial<FlowLane> = {}): FlowLane {
  return {
    id,
    title: id,
    type: "feature",
    state: "Waiting its turn",
    reason: "",
    merged: false,
    dependsOn: [],
    splitInto: [],
    steps: ALL_STEPS.map((s) => mkStep(s)),
    rework: [],
    cost: { tokens: 0, usd: 0, seconds: 0 },
    ...opts,
  }
}

test("zero-lane graph has finite positive dimensions and a pre-to-post edge", () => {
  const graph: FlowGraph = {
    lastSeq: 1,
    active: false,
    pre: [mkStage("human", "done"), mkStage("context", "parked"), mkStage("strategist", "pending")],
    lanes: [],
    post: [mkStage("release"), mkStage("bugbash"), mkStage("live")],
  }

  const res = layoutFlowGraph(graph, "simple")
  expect(Number.isFinite(res.width) && res.width > 0).toBe(true)
  expect(Number.isFinite(res.height) && res.height > 0).toBe(true)
  expect(res.lanes).toHaveLength(0)
  expect(res.stages).toHaveLength(6)
  expect(res.edges.some((e) => e.id === "pre-post:strategist->release")).toBe(true)
})

test("multi-layer dependsOn and splitInto place dependent lanes to the right without overlap", () => {
  const graph: FlowGraph = {
    lastSeq: 10,
    active: true,
    pre: [mkStage("human", "done"), mkStage("context", "done"), mkStage("strategist", "done")],
    lanes: [
      mkLane("t1", { state: "Split", splitInto: ["t1-1"], steps: [mkStep("analyze", "done")] }),
      mkLane("t1-1", { parent: "t1" }),
      mkLane("t2"),
      mkLane("t3", { dependsOn: ["t1-1", "t2"] }),
    ],
    post: [mkStage("release"), mkStage("bugbash"), mkStage("live")],
  }

  const res = layoutFlowGraph(graph, "simple")
  const byId = new Map(res.lanes.map((l) => [l.lane.id, l]))

  const t1 = byId.get("t1")!
  const t2 = byId.get("t2")!
  const t11 = byId.get("t1-1")!
  const t3 = byId.get("t3")!

  expect(t1.layer).toBe(0)
  expect(t2.layer).toBe(0)
  expect(t11.layer).toBe(1)
  expect(t3.layer).toBe(2)

  expect(t11.x).toBeGreaterThan(t1.x + t1.width)
  expect(t3.x).toBeGreaterThan(t11.x + t11.width)

  for (let i = 0; i < res.lanes.length; i++) {
    for (let j = i + 1; j < res.lanes.length; j++) {
      const a = res.lanes[i]!
      const b = res.lanes[j]!
      const overlapX = a.x < b.x + b.width && a.x + a.width > b.x
      const overlapY = a.y < b.y + b.height && a.y + a.height > b.y
      expect(overlapX && overlapY).toBe(false)
    }
  }
})

test("simple mode collapses 11 steps into 4 phases and keeps unrecognized steps", () => {
  const lane = mkLane("t1", {
    steps: [
      mkStep("analyze", "done"),
      mkStep("engineer", "done"),
      mkStep("qc", "done"),
      mkStep("ui-check", "running"),
      mkStep("deslop"),
      mkStep("red-team"),
      mkStep("code-review"),
      mkStep("merge-policy"),
      mkStep("custom-gate", "parked"),
      mkStep("merge"),
      mkStep("deploy-dry-run"),
      mkStep("sre"),
    ],
  })

  const res = layoutFlowGraph({ lastSeq: 1, active: true, pre: [], lanes: [lane], post: [] }, "simple")
  const positioned = res.lanes[0]!
  expect(positioned.steps.map((s) => s.key)).toEqual(["plan", "build", "check", "custom-gate", "ship"])
  expect(positioned.steps[2]?.status).toBe("running")
  expect(positioned.steps[2]?.detail).toBe("Screens")
  expect(positioned.steps[3]?.status).toBe("parked")
})

test("detailed mode renders all 11 steps and distinct non-overlapping rework arc labels", () => {
  const lane = mkLane("t1", {
    rework: [
      { from: "qc", to: "engineer", kind: "fix-attempt", count: 2 },
      { from: "code-review", to: "analyze", kind: "retry-token", count: 1 },
    ],
  })

  const res = layoutFlowGraph({ lastSeq: 1, active: false, pre: [], lanes: [lane], post: [] }, "detailed")
  expect(res.lanes[0]?.steps).toHaveLength(11)

  const reworks = res.edges.filter((e) => e.kind === "rework")
  expect(reworks).toHaveLength(2)
  expect(reworks.map((r) => r.label).sort()).toEqual(["×1 retry", "×2 fix"])
  expect(reworks[0]?.labelY).not.toBe(reworks[1]?.labelY)
})

test("computeFocusBox frames running lane tightly in a multi-layer graph", () => {
  const graph: FlowGraph = {
    lastSeq: 20,
    active: true,
    pre: [mkStage("human", "done"), mkStage("context", "done"), mkStage("strategist", "done")],
    lanes: [
      mkLane("t1", { state: "Split", splitInto: ["t1-1"], steps: [mkStep("analyze", "done")] }),
      mkLane("t1-1", {
        parent: "t1",
        state: "Split",
        splitInto: ["t1-1-1", "t1-1-2"],
        steps: [mkStep("analyze", "done"), mkStep("engineer", "sent-back")],
      }),
      mkLane("t1-1-1", {
        parent: "t1-1",
        steps: ALL_STEPS.map((s) => (s === "analyze" || s === "engineer" ? mkStep(s, "done") : s === "qc" ? mkStep(s, "running") : mkStep(s))),
      }),
      mkLane("t1-1-2", { parent: "t1-1", dependsOn: ["t1-1-1"] }),
      mkLane("t2", { dependsOn: ["t1"] }),
    ],
    post: [mkStage("release"), mkStage("bugbash"), mkStage("live")],
  }

  const layout = layoutFlowGraph(graph, "simple")
  const focus = computeFocusBox(layout, "simple")
  const targetLane = layout.lanes.find((l) => l.lane.id === "t1-1-1")!
  expect(focus.kind).toBe("active")
  expect(focus.width).toBeLessThan(layout.width / 2)
  expect(focus.x).toBeLessThanOrEqual(targetLane.x)
  expect(focus.x + focus.width).toBeGreaterThanOrEqual(targetLane.x + targetLane.width)
})

test("computeFocusBox ignores split parent sent-back and focuses on stopped non-split lane", () => {
  const graph: FlowGraph = {
    lastSeq: 25,
    active: false,
    pre: [mkStage("human", "done"), mkStage("context", "done"), mkStage("strategist", "done")],
    lanes: [
      mkLane("t1", { state: "Split", splitInto: ["t1-1"], steps: [mkStep("analyze", "done")] }),
      mkLane("t1-1", {
        parent: "t1",
        state: "Split",
        splitInto: ["t1-1-1", "t1-1-2"],
        steps: [mkStep("analyze", "done"), mkStep("engineer", "sent-back")],
      }),
      mkLane("t1-1-1", {
        parent: "t1-1",
        steps: ALL_STEPS.map((s) => (s === "analyze" || s === "engineer" ? mkStep(s, "done") : s === "qc" ? mkStep(s, "stopped") : mkStep(s))),
      }),
      mkLane("t1-1-2", { parent: "t1-1", dependsOn: ["t1-1-1"] }),
    ],
    post: [mkStage("release"), mkStage("bugbash"), mkStage("live")],
  }

  const layout = layoutFlowGraph(graph, "detailed")
  const focus = computeFocusBox(layout, "detailed")
  const stoppedLane = layout.lanes.find((l) => l.lane.id === "t1-1-1")!
  const splitParent = layout.lanes.find((l) => l.lane.id === "t1-1")!
  expect(focus.kind).toBe("attention")
  expect(focus.targetKey).toContain("l:t1-1-1:")
  expect(focus.targetKey).not.toContain("t1-1:")
  expect(focus.x).toBeGreaterThan(splitParent.x)
  expect(focus.width).toBeLessThan(stoppedLane.width)
})

test("computeFocusBox zooms out to full pipeline when build is done", () => {
  const graph: FlowGraph = {
    lastSeq: 30,
    active: false,
    pre: [mkStage("human", "done"), mkStage("context", "done"), mkStage("strategist", "done")],
    lanes: [
      mkLane("t1", { steps: ALL_STEPS.map((s) => mkStep(s, "done")) }),
      mkLane("t2", { dependsOn: ["t1"], steps: ALL_STEPS.map((s) => mkStep(s, "done")) }),
    ],
    post: [mkStage("release", "done"), mkStage("bugbash", "parked"), mkStage("live", "parked")],
  }

  const layout = layoutFlowGraph(graph, "simple")
  const focus = computeFocusBox(layout, "simple")
  expect(focus).toEqual({
    kind: "all",
    label: "Full pipeline",
    targetKey: "all",
    x: 0,
    y: 0,
    width: layout.width,
    height: layout.height,
  })
})

test("split parent resolves downstream dependsOn to terminal child leaf for layer, dep edge, and release join", () => {
  const graph: FlowGraph = {
    lastSeq: 40,
    active: true,
    pre: [mkStage("human", "done"), mkStage("context", "done"), mkStage("strategist", "done")],
    lanes: [
      mkLane("t1", { state: "Split", splitInto: ["t1-1", "t1-2"], steps: [mkStep("analyze", "done")] }),
      mkLane("t1-1", { parent: "t1", merged: true, steps: ALL_STEPS.map((s) => mkStep(s, "done")) }),
      mkLane("t1-2", { parent: "t1", dependsOn: ["t1-1"], merged: true, steps: ALL_STEPS.map((s) => mkStep(s, "done")) }),
      mkLane("t2", { dependsOn: ["t1"] }),
    ],
    post: [mkStage("release"), mkStage("bugbash"), mkStage("live")],
  }

  const res = layoutFlowGraph(graph, "simple")
  const byId = new Map(res.lanes.map((l) => [l.lane.id, l]))
  expect(byId.get("t1")?.layer).toBe(0)
  expect(byId.get("t1-1")?.layer).toBe(1)
  expect(byId.get("t1-2")?.layer).toBe(2)
  expect(byId.get("t2")?.layer).toBe(3)

  const deps = res.edges.filter((e) => e.kind === "dependency" && e.id.endsWith("->t2"))
  expect(deps.map((e) => ({ id: e.id, status: e.status }))).toEqual([{ id: "dep:t1-2->t2", status: "done" }])

  const joins = res.edges.filter((e) => e.kind === "join")
  expect(joins.map((e) => e.id)).toEqual(["join:t2->release"])
})
