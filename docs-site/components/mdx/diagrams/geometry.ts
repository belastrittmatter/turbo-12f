import type { AnchorSide, DiagramEdge, DiagramNode, DiagramZone, EdgeCurve, Point } from './types';

export const VIEWBOX_PADDING = 8;
export const ZONE_HEADER_CLEARANCE = 24;
export const EDGE_LABEL_HEIGHT = 18;

export interface Box {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

export function getZoneHeaderBox(zone: Pick<DiagramZone, 'x' | 'y' | 'label'>): Box & {
  readonly textX: number;
  readonly textY: number;
} {
  const textX = zone.x + 12;
  const textY = zone.y + 18;
  return {
    x: textX,
    y: zone.y + 7,
    width: zone.label.length * 6.8 + 8,
    height: 15,
    textX,
    textY,
  };
}

export interface EdgeLabelBox {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
  readonly cx: number;
  readonly cy: number;
}

export interface ResolvedEdgeGeometry {
  readonly fromSide: AnchorSide;
  readonly toSide: AnchorSide;
  readonly fromPt: Point;
  readonly toPt: Point;
  readonly path: string;
  readonly labelBox: EdgeLabelBox | null;
}

export function getEdgeLabelWidth(label: string): number {
  return Math.max(36, label.length * 6.3 + 14);
}

export function getNodeAnchor(node: DiagramNode, side: AnchorSide, offset = 0): Point {
  switch (side) {
    case 'top':
      return { x: node.x + node.width / 2 + offset, y: node.y };
    case 'bottom':
      return { x: node.x + node.width / 2 + offset, y: node.y + node.height };
    case 'left':
      return { x: node.x, y: node.y + node.height / 2 + offset };
    case 'right':
      return { x: node.x + node.width, y: node.y + node.height / 2 + offset };
  }
}

export function inferSides(
  from: DiagramNode,
  to: DiagramNode,
): { readonly fromSide: AnchorSide; readonly toSide: AnchorSide } {
  const dx = to.x + to.width / 2 - (from.x + from.width / 2);
  const dy = to.y + to.height / 2 - (from.y + from.height / 2);
  if (Math.abs(dx) >= Math.abs(dy)) {
    return dx >= 0 ? { fromSide: 'right', toSide: 'left' } : { fromSide: 'left', toSide: 'right' };
  }
  return dy >= 0 ? { fromSide: 'bottom', toSide: 'top' } : { fromSide: 'top', toSide: 'bottom' };
}

function sideVector(side: AnchorSide): Point {
  switch (side) {
    case 'top':
      return { x: 0, y: -1 };
    case 'right':
      return { x: 1, y: 0 };
    case 'bottom':
      return { x: 0, y: 1 };
    case 'left':
      return { x: -1, y: 0 };
  }
}

function roundedPolylinePath(points: readonly Point[], radius: number): string {
  const first = points[0];
  if (!first) return '';
  if (points.length === 1) return `M ${first.x} ${first.y}`;
  if (points.length === 2) {
    const second = points[1];
    return `M ${first.x} ${first.y} L ${second.x} ${second.y}`;
  }

  const commands: string[] = [`M ${first.x} ${first.y}`];
  for (let i = 1; i < points.length - 1; i += 1) {
    const prev = points[i - 1];
    const curr = points[i];
    const next = points[i + 1];

    const vInX = curr.x - prev.x;
    const vInY = curr.y - prev.y;
    const lenIn = Math.hypot(vInX, vInY);

    const vOutX = next.x - curr.x;
    const vOutY = next.y - curr.y;
    const lenOut = Math.hypot(vOutX, vOutY);

    if (lenIn < 0.5 || lenOut < 0.5) {
      commands.push(`L ${curr.x} ${curr.y}`);
      continue;
    }

    const r = Math.min(radius, lenIn / 2, lenOut / 2);
    const startX = curr.x - (vInX / lenIn) * r;
    const startY = curr.y - (vInY / lenIn) * r;
    const endX = curr.x + (vOutX / lenOut) * r;
    const endY = curr.y + (vOutY / lenOut) * r;
    commands.push(`L ${startX.toFixed(2)} ${startY.toFixed(2)}`);
    commands.push(`Q ${curr.x} ${curr.y} ${endX.toFixed(2)} ${endY.toFixed(2)}`);
  }

  const last = points[points.length - 1];
  commands.push(`L ${last.x} ${last.y}`);
  return commands.join(' ');
}

function orthogonalRoute(
  fromPt: Point,
  toPt: Point,
  fromSide: AnchorSide,
  toSide: AnchorSide,
  waypoints?: readonly Point[],
): readonly Point[] {
  if (waypoints && waypoints.length > 0) {
    return [fromPt, ...waypoints, toPt];
  }
  if (Math.abs(fromPt.x - toPt.x) < 1 || Math.abs(fromPt.y - toPt.y) < 1) {
    return [fromPt, toPt];
  }
  const fromHorizontal = fromSide === 'left' || fromSide === 'right';
  const toHorizontal = toSide === 'left' || toSide === 'right';
  if (fromHorizontal && toHorizontal) {
    const midX = (fromPt.x + toPt.x) / 2;
    return [fromPt, { x: midX, y: fromPt.y }, { x: midX, y: toPt.y }, toPt];
  }
  if (!fromHorizontal && !toHorizontal) {
    const midY = (fromPt.y + toPt.y) / 2;
    return [fromPt, { x: fromPt.x, y: midY }, { x: toPt.x, y: midY }, toPt];
  }
  if (fromHorizontal) {
    return [fromPt, { x: toPt.x, y: fromPt.y }, toPt];
  }
  return [fromPt, { x: fromPt.x, y: toPt.y }, toPt];
}

function polylineMidpoint(pts: readonly Point[], ox: number, oy: number): Point {
  const segLengths: number[] = [];
  let total = 0;
  for (let i = 0; i < pts.length - 1; i += 1) {
    const a = pts[i];
    const b = pts[i + 1];
    const len = Math.hypot(b.x - a.x, b.y - a.y);
    segLengths.push(len);
    total += len;
  }

  if (total < 1) {
    return { x: pts[0].x + ox, y: pts[0].y + oy };
  }

  let remaining = total * 0.5;
  for (let i = 0; i < segLengths.length; i += 1) {
    const len = segLengths[i];
    const a = pts[i];
    const b = pts[i + 1];
    if (remaining <= len || i === segLengths.length - 1) {
      const t = len > 0 ? remaining / len : 0;
      return {
        x: a.x + (b.x - a.x) * t + ox,
        y: a.y + (b.y - a.y) * t + oy,
      };
    }
    remaining -= len;
  }

  return { x: pts[0].x + ox, y: pts[0].y + oy };
}

function computeCubicHandles(
  fromPt: Point,
  toPt: Point,
  fromSide: AnchorSide,
  toSide: AnchorSide,
): { readonly c1x: number; readonly c1y: number; readonly c2x: number; readonly c2y: number } {
  const dx = toPt.x - fromPt.x;
  const dy = toPt.y - fromPt.y;
  const outVec = sideVector(fromSide);
  const inVec = sideVector(toSide);
  const handle = Math.max(24, Math.min(84, Math.hypot(dx, dy) * 0.4));
  return {
    c1x: fromPt.x + outVec.x * handle,
    c1y: fromPt.y + outVec.y * handle,
    c2x: toPt.x + inVec.x * handle,
    c2y: toPt.y + inVec.y * handle,
  };
}

export function buildEdgePath(
  fromPt: Point,
  toPt: Point,
  fromSide: AnchorSide,
  toSide: AnchorSide,
  curve: EdgeCurve = 'smooth',
  waypoints?: readonly Point[],
): string {
  if (curve === 'orthogonal') {
    return roundedPolylinePath(orthogonalRoute(fromPt, toPt, fromSide, toSide, waypoints), 8);
  }

  if (waypoints && waypoints.length > 0) {
    return roundedPolylinePath([fromPt, ...waypoints, toPt], 14);
  }

  const dx = toPt.x - fromPt.x;
  const dy = toPt.y - fromPt.y;
  if (Math.abs(dx) < 1 || Math.abs(dy) < 1) {
    return `M ${fromPt.x} ${fromPt.y} L ${toPt.x} ${toPt.y}`;
  }

  const { c1x, c1y, c2x, c2y } = computeCubicHandles(fromPt, toPt, fromSide, toSide);
  return `M ${fromPt.x} ${fromPt.y} C ${c1x.toFixed(2)} ${c1y.toFixed(2)}, ${c2x.toFixed(2)} ${c2y.toFixed(2)}, ${toPt.x} ${toPt.y}`;
}

export function getEdgeLabelPosition(
  fromPt: Point,
  toPt: Point,
  fromSide: AnchorSide,
  toSide: AnchorSide,
  curve: EdgeCurve = 'smooth',
  waypoints?: readonly Point[],
  offset?: Point,
): Point {
  const ox = offset?.x ?? 0;
  const oy = offset?.y ?? 0;

  if (curve === 'orthogonal') {
    return polylineMidpoint(orthogonalRoute(fromPt, toPt, fromSide, toSide, waypoints), ox, oy);
  }

  if (waypoints && waypoints.length > 0) {
    return polylineMidpoint([fromPt, ...waypoints, toPt], ox, oy);
  }

  if (Math.abs(toPt.x - fromPt.x) < 1 || Math.abs(toPt.y - fromPt.y) < 1) {
    return {
      x: (fromPt.x + toPt.x) / 2 + ox,
      y: (fromPt.y + toPt.y) / 2 + oy,
    };
  }

  const { c1x, c1y, c2x, c2y } = computeCubicHandles(fromPt, toPt, fromSide, toSide);
  return {
    x: (fromPt.x + 3 * c1x + 3 * c2x + toPt.x) / 8 + ox,
    y: (fromPt.y + 3 * c1y + 3 * c2y + toPt.y) / 8 + oy,
  };
}

export function resolveEdgeGeometry(
  edge: DiagramEdge,
  fromNode: DiagramNode,
  toNode: DiagramNode,
): ResolvedEdgeGeometry {
  const inferred = inferSides(fromNode, toNode);
  const fromSide = edge.fromSide ?? inferred.fromSide;
  const toSide = edge.toSide ?? inferred.toSide;
  const fromPt = getNodeAnchor(fromNode, fromSide, edge.fromOffset);
  const toPt = getNodeAnchor(toNode, toSide, edge.toOffset);
  const curve = edge.curve ?? 'smooth';
  const path = buildEdgePath(fromPt, toPt, fromSide, toSide, curve, edge.waypoints);

  let labelBox: EdgeLabelBox | null = null;
  if (edge.label) {
    const pos = getEdgeLabelPosition(
      fromPt,
      toPt,
      fromSide,
      toSide,
      curve,
      edge.waypoints,
      edge.labelOffset,
    );
    const width = getEdgeLabelWidth(edge.label);
    labelBox = {
      x: pos.x - width / 2,
      y: pos.y - EDGE_LABEL_HEIGHT / 2,
      width,
      height: EDGE_LABEL_HEIGHT,
      cx: pos.x,
      cy: pos.y,
    };
  }

  return { fromSide, toSide, fromPt, toPt, path, labelBox };
}

export function getDecisionPoints(node: DiagramNode): string {
  const cx = node.x + node.width / 2;
  const cy = node.y + node.height / 2;
  return `${cx},${node.y} ${node.x + node.width},${cy} ${cx},${node.y + node.height} ${node.x},${cy}`;
}
