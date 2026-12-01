import type { FlowGraph, FlowLane, NodeStatus, ReworkEdge, StageNode, StepNode } from "@/api/types"
import { stepLabel } from "@/lib/steps"

export const FLOW_LAYOUT = {
  PAD: 48,
  STAGE_W: 164,
  STAGE_H: 74,
  STAGE_GAP: 44,
  ZONE_GAP: 64,
  LAYER_GAP_X: 72,
  LANE_GAP_Y: 28,
  LANE_PAD_X: 16,
  LANE_HEADER_H: 42,
  LANE_PAD_TOP: 12,
  LANE_PAD_BOTTOM: 16,
  STEP_W: 132,
  STEP_H: 58,
  STEP_GAP: 22,
  REWORK_LANE_STRIDE: 22,
} as const

export type LayoutMode = "simple" | "detailed"

export type PositionedStage = {
  zone: "pre" | "post"
  stage: StageNode
  x: number
  y: number
  width: number
  height: number
}

export type DisplayStep = {
  key: string
  label: string
  iconId: string
  status: NodeStatus
  detail: string
  attempts: number
  findingCount: number
  seconds: number
  usd: number
  tokens: number
  model?: string
  rawSteps: StepNode[]
  x: number
  y: number
  width: number
  height: number
}

export type PositionedLane = {
  lane: FlowLane
  layer: number
  isSplit: boolean
  steps: DisplayStep[]
  x: number
  y: number
  width: number
  height: number
}

export type EdgeKind = "flow" | "dependency" | "split" | "join" | "rework"

export type PositionedEdge = {
  id: string
  kind: EdgeKind
  status: NodeStatus
  path: string
  label?: string
  labelX?: number
  labelY?: number
}

export type LayoutResult = {
  width: number
  height: number
  stages: PositionedStage[]
  lanes: PositionedLane[]
  edges: PositionedEdge[]
}

const SIMPLE_BUCKETS: { key: string; label: string; iconId: string; stepIds: string[] }[] = [
  { key: "plan", label: "Plan", iconId: "analyze", stepIds: ["analyze"] },
  { key: "build", label: "Build", iconId: "engineer", stepIds: ["engineer"] },
  {
    key: "check",
    label: "Checks",
    iconId: "qc",
    stepIds: ["qc", "ui-check", "deslop", "red-team", "code-review", "qa", "merge-policy"],
  },
  { key: "ship", label: "Stage", iconId: "merge", stepIds: ["merge", "deploy-dry-run", "sre"] },
]

const BUCKET_BY_STEP = new Map<string, (typeof SIMPLE_BUCKETS)[number]>()
for (const b of SIMPLE_BUCKETS) {
  for (const id of b.stepIds) BUCKET_BY_STEP.set(id, b)
}

const STATUS_PRIORITY: NodeStatus[] = ["stopped", "parked", "running", "sent-back"]

function rollupStatus(raw: StepNode[]): NodeStatus {
  for (const status of STATUS_PRIORITY) {
    if (raw.some((s) => s.status === status)) return status
  }
  if (raw.length > 0 && raw.every((s) => s.status === "done")) return "done"
  return "pending"
}

function summarizeGroupDetail(raw: StepNode[], status: NodeStatus): string {
  const single = raw.length === 1 ? raw[0] : undefined
  if (single) {
    if (single.status === "running") return "Running"
    if (single.status === "stopped") return "Stopped"
    if (single.status === "parked") return "Needs OK"
    if (single.status === "sent-back") return "Sent back"
    if (single.status === "done") return "Done"
    return "Pending"
  }
  for (const prio of STATUS_PRIORITY) {
    const match = raw.find((s) => s.status === prio)
    if (match) return stepLabel(match.id)
  }
  const doneCount = raw.filter((s) => s.status === "done").length
  if (doneCount > 0 && doneCount < raw.length) return `${doneCount}/${raw.length} done`
  if (status === "done") return `${raw.length}/${raw.length} done`
  return `${raw.length} steps`
}

type PreparedLane = {
  lane: FlowLane
  isSplit: boolean
  steps: Omit<DisplayStep, "x" | "y" | "width" | "height">[]
  rework: ReworkEdge[]
}

function prepareLaneSteps(lane: FlowLane, mode: LayoutMode): PreparedLane {
  const isSplit = lane.splitInto.length > 0
  if (mode === "detailed" || isSplit) {
    const stepMap = new Set(lane.steps.map((s) => s.id))
    const steps = lane.steps.map((s) => ({
      key: s.id,
      label: stepLabel(s.id),
      iconId: s.id,
      status: s.status,
      detail: summarizeGroupDetail([s], s.status),
      attempts: s.attempts,
      findingCount: s.findingCount,
      seconds: s.seconds,
      usd: s.usd,
      tokens: s.tokens,
      model: s.model,
      rawSteps: [s],
    }))
    const rework = lane.rework.filter((r) => r.from !== r.to && stepMap.has(r.from) && stepMap.has(r.to))
    return { lane, isSplit, steps, rework }
  }

  const order: { key: string; label: string; iconId: string; rawSteps: StepNode[] }[] = []
  const byKey = new Map<string, { key: string; label: string; iconId: string; rawSteps: StepNode[] }>()
  const stepToKey = new Map<string, string>()

  for (const s of lane.steps) {
    const bucket = BUCKET_BY_STEP.get(s.id)
    if (bucket) {
      let group = byKey.get(bucket.key)
      if (!group) {
        group = { key: bucket.key, label: bucket.label, iconId: bucket.iconId, rawSteps: [] }
        byKey.set(bucket.key, group)
        order.push(group)
      }
      group.rawSteps.push(s)
      stepToKey.set(s.id, bucket.key)
    } else {
      const solo = { key: s.id, label: stepLabel(s.id), iconId: s.id, rawSteps: [s] }
      byKey.set(s.id, solo)
      order.push(solo)
      stepToKey.set(s.id, s.id)
    }
  }

  const steps = order.map((g) => {
    const status = rollupStatus(g.rawSteps)
    let attempts = 0
    let findingCount = 0
    let seconds = 0
    let usd = 0
    let tokens = 0
    let model: string | undefined
    for (const s of g.rawSteps) {
      attempts += s.attempts
      findingCount += s.findingCount
      seconds += s.seconds
      usd += s.usd
      tokens += s.tokens
      if (s.model) model = s.model
    }
    return {
      key: g.key,
      label: g.label,
      iconId: g.iconId,
      status,
      detail: summarizeGroupDetail(g.rawSteps, status),
      attempts,
      findingCount,
      seconds,
      usd,
      tokens,
      model,
      rawSteps: g.rawSteps,
    }
  })

  const reworkMap = new Map<string, ReworkEdge>()
  for (const r of lane.rework) {
    const from = stepToKey.get(r.from) ?? r.from
    const to = stepToKey.get(r.to) ?? r.to
    if (from === to || !byKey.has(from) || !byKey.has(to)) continue
    const k = `${from}|${to}|${r.kind}`
    const prev = reworkMap.get(k)
    if (prev) prev.count += r.count
    else reworkMap.set(k, { from, to, kind: r.kind, count: r.count })
  }

  const rework = [...reworkMap.values()].sort((a, b) => a.from.localeCompare(b.from) || a.to.localeCompare(b.to) || a.kind.localeCompare(b.kind))
  return { lane, isSplit, steps, rework }
}

function cubicH(x1: number, y1: number, x2: number, y2: number): string {
  const mx = (x1 + x2) / 2
  return `M ${x1} ${y1} C ${mx} ${y1}, ${mx} ${y2}, ${x2} ${y2}`
}

function chainStatus(from: NodeStatus, to: NodeStatus): NodeStatus {
  if (to !== "pending") return to
  return from === "done" ? "done" : "pending"
}

export function layoutFlowGraph(graph: FlowGraph, mode: LayoutMode): LayoutResult {
  const {
    PAD,
    STAGE_W,
    STAGE_H,
    STAGE_GAP,
    ZONE_GAP,
    LAYER_GAP_X,
    LANE_GAP_Y,
    LANE_PAD_X,
    LANE_HEADER_H,
    LANE_PAD_TOP,
    LANE_PAD_BOTTOM,
    STEP_W,
    STEP_H,
    STEP_GAP,
    REWORK_LANE_STRIDE,
  } = FLOW_LAYOUT

  const prepared = graph.lanes.map((l) => prepareLaneSteps(l, mode))
  const laneById = new Map(prepared.map((p) => [p.lane.id, p]))
  const splitChildren = new Map<string, string[]>()
  for (const p of prepared) {
    if (p.lane.parent && laneById.has(p.lane.parent)) {
      const list = splitChildren.get(p.lane.parent) ?? []
      if (!list.includes(p.lane.id)) list.push(p.lane.id)
      splitChildren.set(p.lane.parent, list)
    }
    for (const ch of p.lane.splitInto) {
      if (laneById.has(ch)) {
        const list = splitChildren.get(p.lane.id) ?? []
        if (!list.includes(ch)) list.push(ch)
        splitChildren.set(p.lane.id, list)
      }
    }
  }
  const collectNonSplitDescendants = (id: string, seen = new Set<string>()): string[] => {
    if (seen.has(id)) return []
    seen.add(id)
    const p = laneById.get(id)
    if (!p) return []
    if (!p.isSplit) return [id]
    const out: string[] = []
    for (const ch of splitChildren.get(id) ?? []) {
      for (const leaf of collectNonSplitDescendants(ch, seen)) {
        if (!out.includes(leaf)) out.push(leaf)
      }
    }
    return out
  }
  const resolveDepIds = (depId: string): string[] => {
    const p = laneById.get(depId)
    if (!p) return []
    if (!p.isSplit) return [depId]
    const desc = collectNonSplitDescendants(depId)
    if (desc.length === 0) return [depId]
    const descSet = new Set(desc)
    const waitedInside = new Set<string>()
    for (const id of desc) {
      const item = laneById.get(id)
      if (!item) continue
      for (const d of item.lane.dependsOn) {
        const sub = laneById.get(d)?.isSplit ? collectNonSplitDescendants(d) : [d]
        for (const r of sub) {
          if (descSet.has(r)) waitedInside.add(r)
        }
      }
    }
    const terminal = desc.filter((id) => !waitedInside.has(id))
    return terminal.length > 0 ? terminal : desc
  }

  const layerMemo = new Map<string, number>()
  const visiting = new Set<string>()
  const computeLayer = (id: string): number => {
    const cached = layerMemo.get(id)
    if (cached !== undefined) return cached
    if (visiting.has(id)) return 0
    const p = laneById.get(id)
    if (!p) return 0
    visiting.add(id)
    let maxParent = -1
    if (p.lane.parent && laneById.has(p.lane.parent)) {
      maxParent = Math.max(maxParent, computeLayer(p.lane.parent))
    }
    for (const dep of p.lane.dependsOn) {
      for (const target of resolveDepIds(dep)) {
        maxParent = Math.max(maxParent, computeLayer(target))
      }
    }
    visiting.delete(id)
    const layer = maxParent + 1
    layerMemo.set(id, layer)
    return layer
  }

  type ColumnItem = PreparedLane & { layer: number; w: number; h: number }
  type Column = { items: ColumnItem[]; width: number; height: number }
  const columns: Column[] = []
  for (const p of prepared) {
    const layer = computeLayer(p.lane.id)
    while (columns.length <= layer) columns.push({ items: [], width: 0, height: 0 })
    const col = columns[layer]
    if (!col) continue
    const stepsWidth = p.steps.length * STEP_W + Math.max(0, p.steps.length - 1) * STEP_GAP
    const w = Math.max(260, LANE_PAD_X * 2 + stepsWidth)
    const reworkReserve = p.rework.length > 0 ? 20 + p.rework.length * REWORK_LANE_STRIDE : 0
    const h = LANE_HEADER_H + LANE_PAD_TOP + STEP_H + LANE_PAD_BOTTOM + reworkReserve
    col.items.push({ ...p, layer, w, h })
    col.width = Math.max(col.width, w)
  }

  let maxColHeight = 0
  for (const col of columns) {
    if (col.items.length === 0) continue
    col.height = col.items.reduce((sum, item) => sum + item.h, 0) + (col.items.length - 1) * LANE_GAP_Y
    maxColHeight = Math.max(maxColHeight, col.height)
  }

  const contentHeight = Math.max(STAGE_H, maxColHeight)
  const height = Math.max(PAD * 2 + STAGE_H, PAD * 2 + contentHeight)
  const midY = height / 2

  const stages: PositionedStage[] = []
  let curX = PAD
  for (let i = 0; i < graph.pre.length; i++) {
    const stage = graph.pre[i]
    if (!stage) continue
    stages.push({
      zone: "pre",
      stage,
      x: curX,
      y: midY - STAGE_H / 2,
      width: STAGE_W,
      height: STAGE_H,
    })
    curX += STAGE_W + (i < graph.pre.length - 1 ? STAGE_GAP : 0)
  }

  const hasLanes = prepared.length > 0
  const preEndX = graph.pre.length > 0 ? curX : PAD
  const lanesStartX = graph.pre.length > 0 ? preEndX + ZONE_GAP : PAD

  const lanes: PositionedLane[] = []
  const positionedById = new Map<string, PositionedLane>()
  let colX = lanesStartX
  if (hasLanes) {
    for (let c = 0; c < columns.length; c++) {
      const col = columns[c]
      if (!col) continue
      let curY = midY - col.height / 2
      for (const item of col.items) {
        const steps: DisplayStep[] = item.steps.map((st, idx) => ({
          ...st,
          x: colX + LANE_PAD_X + idx * (STEP_W + STEP_GAP),
          y: curY + LANE_HEADER_H + LANE_PAD_TOP,
          width: STEP_W,
          height: STEP_H,
        }))
        const positioned: PositionedLane = {
          lane: item.lane,
          layer: item.layer,
          isSplit: item.isSplit,
          steps,
          x: colX,
          y: curY,
          width: item.w,
          height: item.h,
        }
        lanes.push(positioned)
        positionedById.set(item.lane.id, positioned)
        curY += item.h + LANE_GAP_Y
      }
      colX += col.width + (c < columns.length - 1 ? LAYER_GAP_X : 0)
    }
  }

  const postStartX = hasLanes ? colX + ZONE_GAP : lanesStartX
  let postX = postStartX
  for (let i = 0; i < graph.post.length; i++) {
    const stage = graph.post[i]
    if (!stage) continue
    stages.push({
      zone: "post",
      stage,
      x: postX,
      y: midY - STAGE_H / 2,
      width: STAGE_W,
      height: STAGE_H,
    })
    postX += STAGE_W + (i < graph.post.length - 1 ? STAGE_GAP : 0)
  }

  const width = Math.max(PAD * 2 + STAGE_W, (graph.post.length > 0 ? postX : colX) + PAD)

  const preStages = stages.filter((s) => s.zone === "pre")
  const postStages = stages.filter((s) => s.zone === "post")
  const edges: PositionedEdge[] = []

  for (let i = 0; i < preStages.length - 1; i++) {
    const a = preStages[i]
    const b = preStages[i + 1]
    if (!a || !b) continue
    edges.push({
      id: `pre:${a.stage.id}->${b.stage.id}`,
      kind: "flow",
      status: chainStatus(a.stage.status, b.stage.status),
      path: cubicH(a.x + a.width, a.y + a.height / 2, b.x, b.y + b.height / 2),
    })
  }

  for (let i = 0; i < postStages.length - 1; i++) {
    const a = postStages[i]
    const b = postStages[i + 1]
    if (!a || !b) continue
    edges.push({
      id: `post:${a.stage.id}->${b.stage.id}`,
      kind: "flow",
      status: chainStatus(a.stage.status, b.stage.status),
      path: cubicH(a.x + a.width, a.y + a.height / 2, b.x, b.y + b.height / 2),
    })
  }

  const lastPre = preStages[preStages.length - 1]
  const firstPost = postStages[0]

  if (!hasLanes && lastPre && firstPost) {
    edges.push({
      id: `pre-post:${lastPre.stage.id}->${firstPost.stage.id}`,
      kind: "flow",
      status: firstPost.stage.status !== "pending" ? firstPost.stage.status : "pending",
      path: cubicH(lastPre.x + lastPre.width, lastPre.y + lastPre.height / 2, firstPost.x, firstPost.y + firstPost.height / 2),
    })
  }

  const stepRowMidY = (pl: PositionedLane) => pl.y + LANE_HEADER_H + LANE_PAD_TOP + STEP_H / 2
  const hasIncoming = new Set<string>()
  const hasOutgoing = new Set<string>()
  const emittedPairs = new Set<string>()

  for (const pl of lanes) {
    if (pl.lane.parent) {
      const parent = positionedById.get(pl.lane.parent)
      if (parent) {
        hasIncoming.add(pl.lane.id)
        hasOutgoing.add(parent.lane.id)
        emittedPairs.add(`${parent.lane.id}->${pl.lane.id}`)
        edges.push({
          id: `split:${parent.lane.id}->${pl.lane.id}`,
          kind: "split",
          status: pl.steps.some((s) => s.status !== "pending") ? "done" : "pending",
          path: cubicH(parent.x + parent.width, stepRowMidY(parent), pl.x, stepRowMidY(pl)),
        })
      }
    }
    for (const rawDepId of pl.lane.dependsOn) {
      for (const depId of resolveDepIds(rawDepId)) {
        const dep = positionedById.get(depId)
        if (!dep) continue
        hasIncoming.add(pl.lane.id)
        hasOutgoing.add(dep.lane.id)
        const pairKey = `${dep.lane.id}->${pl.lane.id}`
        if (emittedPairs.has(pairKey)) continue
        emittedPairs.add(pairKey)
        edges.push({
          id: `dep:${dep.lane.id}->${pl.lane.id}`,
          kind: "dependency",
          status: dep.lane.merged ? "done" : "pending",
          path: cubicH(dep.x + dep.width, stepRowMidY(dep), pl.x, stepRowMidY(pl)),
        })
      }
    }
  }

  if (hasLanes && lastPre) {
    for (const pl of lanes) {
      if (hasIncoming.has(pl.lane.id)) continue
      edges.push({
        id: `enter:${lastPre.stage.id}->${pl.lane.id}`,
        kind: "flow",
        status: pl.steps.some((s) => s.status !== "pending") || lastPre.stage.status === "done" ? "done" : "pending",
        path: cubicH(lastPre.x + lastPre.width, lastPre.y + lastPre.height / 2, pl.x, stepRowMidY(pl)),
      })
    }
  }

  for (const p of prepared) {
    const pl = positionedById.get(p.lane.id)
    if (!pl) continue
    const byStep = new Map(pl.steps.map((s) => [s.key, s]))

    for (let i = 0; i < pl.steps.length - 1; i++) {
      const a = pl.steps[i]
      const b = pl.steps[i + 1]
      if (!a || !b) continue
      edges.push({
        id: `step:${pl.lane.id}:${a.key}->${b.key}`,
        kind: "flow",
        status: chainStatus(a.status, b.status),
        path: cubicH(a.x + a.width, a.y + a.height / 2, b.x, b.y + b.height / 2),
      })
    }

    p.rework.forEach((rw, idx) => {
      const from = byStep.get(rw.from)
      const to = byStep.get(rw.to)
      if (!from || !to) return
      const x1 = from.x + from.width / 2
      const y1 = from.y + from.height
      const x2 = to.x + to.width / 2
      const y2 = to.y + to.height
      const drop = 26 + idx * REWORK_LANE_STRIDE
      const arcY = Math.max(y1, y2) + drop
      const label = `×${rw.count} ${rw.kind === "fix-attempt" ? "fix" : "retry"}`
      edges.push({
        id: `rework:${pl.lane.id}:${rw.from}->${rw.to}:${rw.kind}`,
        kind: "rework",
        status: "sent-back",
        path: `M ${x1} ${y1} C ${x1} ${arcY}, ${x2} ${arcY}, ${x2} ${y2}`,
        label,
        labelX: (x1 + x2) / 2,
        labelY: y1 + 0.75 * drop,
      })
    })
  }

  if (hasLanes && firstPost) {
    const leaves = lanes.filter((pl) => !pl.isSplit && !hasOutgoing.has(pl.lane.id))
    const joinSources = leaves.length > 0 ? leaves : lanes.filter((pl) => !pl.isSplit)
    for (const pl of joinSources) {
      const lastStep = pl.steps[pl.steps.length - 1]
      const done = pl.lane.merged || lastStep?.status === "done"
      edges.push({
        id: `join:${pl.lane.id}->${firstPost.stage.id}`,
        kind: "join",
        status: firstPost.stage.status !== "pending" ? firstPost.stage.status : done ? "done" : "pending",
        path: cubicH(pl.x + pl.width, stepRowMidY(pl), firstPost.x, firstPost.y + firstPost.height / 2),
      })
    }
  }

  return { width, height, stages, lanes, edges }
}

export type FocusKind = "active" | "attention" | "all"

export type FocusBox = {
  kind: FocusKind
  label: string
  targetKey: string
  x: number
  y: number
  width: number
  height: number
}

type Rect = { x: number; y: number; width: number; height: number }

const ATTENTION_STATUSES = new Set<NodeStatus>(["stopped", "parked", "sent-back"])
const POST_ATTENTION_STATUSES = new Set<NodeStatus>(["stopped", "sent-back"])

function laneFocusRect(pl: PositionedLane, matchingSteps: DisplayStep[], mode: LayoutMode): Rect {
  if (mode === "simple") {
    return { x: pl.x, y: pl.y, width: pl.width, height: pl.height }
  }
  const minStepX = Math.min(...matchingSteps.map((s) => s.x))
  const maxStepX = Math.max(...matchingSteps.map((s) => s.x + s.width))
  const expand = FLOW_LAYOUT.STEP_W + FLOW_LAYOUT.STEP_GAP + 16
  const x1 = Math.max(pl.x, minStepX - expand)
  const x2 = Math.min(pl.x + pl.width, maxStepX + expand)
  return { x: x1, y: pl.y, width: Math.max(1, x2 - x1), height: pl.height }
}

function unionRects(rects: Rect[], pad: number, maxW: number, maxH: number): Rect {
  const minX = Math.max(0, Math.min(...rects.map((r) => r.x)) - pad)
  const minY = Math.max(0, Math.min(...rects.map((r) => r.y)) - pad)
  const maxX = Math.min(maxW, Math.max(...rects.map((r) => r.x + r.width)) + pad)
  const maxY = Math.min(maxH, Math.max(...rects.map((r) => r.y + r.height)) + pad)
  return { x: minX, y: minY, width: Math.max(1, maxX - minX), height: Math.max(1, maxY - minY) }
}

function collectFocus(
  layout: LayoutResult,
  mode: LayoutMode,
  matchStage: (ps: PositionedStage) => boolean,
  matchStep: (st: DisplayStep) => boolean,
  formatStageKey: (ps: PositionedStage) => string,
  formatStepKey: (st: DisplayStep) => string,
): { rects: Rect[]; keys: string[] } {
  const rects: Rect[] = []
  const keys: string[] = []
  for (const ps of layout.stages) {
    if (matchStage(ps)) {
      rects.push({ x: ps.x, y: ps.y, width: ps.width, height: ps.height })
      keys.push(formatStageKey(ps))
    }
  }
  for (const pl of layout.lanes) {
    if (pl.isSplit) continue
    const hits = pl.steps.filter(matchStep)
    if (hits.length > 0) {
      rects.push(laneFocusRect(pl, hits, mode))
      keys.push(`l:${pl.lane.id}:${hits.map(formatStepKey).join(",")}`)
    }
  }
  return { rects, keys }
}

export function computeFocusBox(layout: LayoutResult, mode: LayoutMode): FocusBox {
  const active = collectFocus(
    layout,
    mode,
    (ps) => ps.stage.status === "running",
    (s) => s.status === "running",
    (ps) => `s:${ps.stage.id}`,
    (s) => s.key,
  )
  if (active.rects.length > 0) {
    const box = unionRects(active.rects, 40, layout.width, layout.height)
    return { kind: "active", label: "Active", targetKey: `active:${active.keys.join("|")}`, ...box }
  }

  const attention = collectFocus(
    layout,
    mode,
    (ps) => (ps.zone === "pre" ? ATTENTION_STATUSES.has(ps.stage.status) : POST_ATTENTION_STATUSES.has(ps.stage.status)),
    (s) => ATTENTION_STATUSES.has(s.status),
    (ps) => `s:${ps.stage.id}:${ps.stage.status}`,
    (s) => `${s.key}=${s.status}`,
  )
  if (attention.rects.length > 0) {
    const box = unionRects(attention.rects, 40, layout.width, layout.height)
    return { kind: "attention", label: "Needs attention", targetKey: `attention:${attention.keys.join("|")}`, ...box }
  }

  return { kind: "all", label: "Full pipeline", targetKey: "all", x: 0, y: 0, width: layout.width, height: layout.height }
}
