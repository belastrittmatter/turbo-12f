import { binariesAndBoundaryDiagram } from './specs/binaries-and-boundary';
import { contextCreatorDiagram } from './specs/context-creator';
import { contextOutputTreeDiagram } from './specs/context-output-tree';
import { contextReadinessDiagram } from './specs/context-readiness';
import { factoryArchitectureDiagram } from './specs/factory-architecture';
import { failureRoutingDiagram } from './specs/failure-routing';
import { orchestratorLanesDiagram } from './specs/orchestrator-lanes';
import { overviewDiagram } from './specs/overview';
import { recordAndStateDiagram } from './specs/record-and-state';
import { recoveryLaddersDiagram } from './specs/recovery-ladders';
import { releaseAndSreDiagram } from './specs/release-and-sre';
import { requestFlowDiagram } from './specs/request-flow';
import { rolesDiagram } from './specs/roles';
import { sandboxAndCagesDiagram } from './specs/sandbox-and-cages';
import { uiAndAccessDiagram } from './specs/ui-and-access';
import type { DiagramSpec } from './types';

export const diagrams = {
  overview: overviewDiagram,
  'factory-architecture': factoryArchitectureDiagram,
  'binaries-and-boundary': binariesAndBoundaryDiagram,
  roles: rolesDiagram,
  'request-flow': requestFlowDiagram,
  'orchestrator-lanes': orchestratorLanesDiagram,
  'failure-routing': failureRoutingDiagram,
  'recovery-ladders': recoveryLaddersDiagram,
  'context-creator': contextCreatorDiagram,
  'context-output-tree': contextOutputTreeDiagram,
  'context-readiness': contextReadinessDiagram,
  'sandbox-and-cages': sandboxAndCagesDiagram,
  'record-and-state': recordAndStateDiagram,
  'release-and-sre': releaseAndSreDiagram,
  'ui-and-access': uiAndAccessDiagram,
} as const satisfies Record<string, DiagramSpec>;

export type DiagramId = keyof typeof diagrams;

export function isDiagramId(value: string): value is DiagramId {
  return Object.hasOwn(diagrams, value);
}

export type {
  AnchorSide,
  DiagramEdge,
  DiagramMotion,
  DiagramNode,
  DiagramScenario,
  DiagramSpec,
  DiagramStep,
  DiagramTone,
  DiagramZone,
  EdgeCurve,
  NodeShape,
  Point,
} from './types';
