export type DiagramTone =
  | 'default'
  | 'primary'
  | 'info'
  | 'success'
  | 'warning'
  | 'error'
  | 'muted';

export type NodeShape = 'card' | 'pill' | 'decision';

export type AnchorSide = 'top' | 'right' | 'bottom' | 'left';

export type ZoneKind = 'boundary' | 'ring' | 'group';

export type EdgeCurve = 'smooth' | 'orthogonal';

export type DiagramMotion = 'running' | 'paused' | 'static';

export interface Point {
  readonly x: number;
  readonly y: number;
}

export interface DiagramZone {
  readonly id: string;
  readonly kind: ZoneKind;
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
  readonly label: string;
  readonly tone?: DiagramTone;
  readonly innerNodes?: readonly string[];
}

export interface DiagramNode {
  readonly id: string;
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
  readonly title: string;
  readonly subtitle?: string;
  readonly badge?: string;
  readonly shape?: NodeShape;
  readonly tone?: DiagramTone;
  readonly description: string;
  readonly codeRef?: string;
}

export interface DiagramEdge {
  readonly id: string;
  readonly from: string;
  readonly to: string;
  readonly fromSide?: AnchorSide;
  readonly toSide?: AnchorSide;
  readonly fromOffset?: number;
  readonly toOffset?: number;
  readonly curve?: EdgeCurve;
  readonly waypoints?: readonly Point[];
  readonly label?: string;
  readonly labelOffset?: Point;
  readonly tone?: DiagramTone;
  readonly ambient?: boolean;
  readonly durationS?: number;
}

export interface DiagramStep {
  readonly id: string;
  readonly title: string;
  readonly description: string;
  readonly codeRef?: string;
  readonly activeNodes: readonly [string, ...string[]];
  readonly activeEdges: readonly string[];
}

export interface DiagramScenario {
  readonly id: string;
  readonly label: string;
  readonly steps: readonly [DiagramStep, ...DiagramStep[]];
}

export interface DiagramSpec {
  readonly id: string;
  readonly title: string;
  readonly summary: string;
  readonly viewBox: {
    readonly width: number;
    readonly height: number;
  };
  readonly zones: readonly DiagramZone[];
  readonly nodes: readonly DiagramNode[];
  readonly edges: readonly DiagramEdge[];
  readonly scenarios: readonly [DiagramScenario, ...DiagramScenario[]];
}
