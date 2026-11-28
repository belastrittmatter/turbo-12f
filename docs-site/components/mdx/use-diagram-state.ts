'use client';

import { type RefObject, useEffect, useState } from 'react';
import type { DiagramNode, DiagramScenario, DiagramSpec, DiagramStep } from './diagrams/types';

export const ZOOM_MIN = 75;
export const ZOOM_MAX = 175;
export const ZOOM_STEP = 25;

export type InteractionMode =
  | { readonly kind: 'ambient' }
  | { readonly kind: 'step'; readonly stepIndex: number }
  | { readonly kind: 'node'; readonly nodeId: string };

export interface DiagramState {
  readonly scenarioIndex: number;
  readonly mode: InteractionMode;
  readonly playing: boolean;
  readonly zoom: number;
  readonly expanded: boolean;
}

export type DiagramAction =
  | { readonly type: 'toggle_play' }
  | { readonly type: 'tick' }
  | { readonly type: 'prev_step' }
  | { readonly type: 'next_step' }
  | { readonly type: 'reset' }
  | { readonly type: 'select_scenario'; readonly index: number }
  | { readonly type: 'select_node'; readonly nodeId: string }
  | { readonly type: 'select_step'; readonly stepIndex: number }
  | { readonly type: 'zoom_out' }
  | { readonly type: 'zoom_in' }
  | { readonly type: 'set_expanded'; readonly expanded: boolean };

export const INITIAL_DIAGRAM_STATE: DiagramState = {
  scenarioIndex: 0,
  mode: { kind: 'ambient' },
  playing: false,
  zoom: 100,
  expanded: false,
};

function stepCountFor(spec: DiagramSpec, scenarioIndex: number): number {
  const scenario = spec.scenarios[scenarioIndex] ?? spec.scenarios[0];
  return scenario.steps.length;
}

export function diagramReducer(
  state: DiagramState,
  action: DiagramAction,
  spec: DiagramSpec,
): DiagramState {
  const stepCount = stepCountFor(spec, state.scenarioIndex);

  switch (action.type) {
    case 'toggle_play': {
      if (stepCount <= 1) {
        return { ...state, playing: false };
      }
      if (state.playing) {
        return { ...state, playing: false };
      }
      return {
        ...state,
        playing: true,
        mode: state.mode.kind === 'step' ? state.mode : { kind: 'step', stepIndex: 0 },
      };
    }
    case 'tick': {
      if (!state.playing || stepCount <= 1) {
        return { ...state, playing: false };
      }
      const nextIndex = state.mode.kind === 'step' ? (state.mode.stepIndex + 1) % stepCount : 0;
      return { ...state, mode: { kind: 'step', stepIndex: nextIndex } };
    }
    case 'prev_step': {
      if (stepCount <= 1) return state;
      const nextIndex =
        state.mode.kind === 'step'
          ? (state.mode.stepIndex - 1 + stepCount) % stepCount
          : stepCount - 1;
      return {
        ...state,
        playing: false,
        mode: { kind: 'step', stepIndex: nextIndex },
      };
    }
    case 'next_step': {
      if (stepCount <= 1) return state;
      const nextIndex = state.mode.kind === 'step' ? (state.mode.stepIndex + 1) % stepCount : 0;
      return {
        ...state,
        playing: false,
        mode: { kind: 'step', stepIndex: nextIndex },
      };
    }
    case 'reset':
      return {
        ...state,
        scenarioIndex: 0,
        playing: false,
        zoom: 100,
        mode: { kind: 'ambient' },
      };
    case 'select_scenario':
      return {
        ...state,
        scenarioIndex: action.index,
        playing: false,
        mode: { kind: 'step', stepIndex: 0 },
      };
    case 'select_node': {
      const mode: InteractionMode =
        state.mode.kind === 'node' && state.mode.nodeId === action.nodeId
          ? { kind: 'ambient' }
          : { kind: 'node', nodeId: action.nodeId };
      return { ...state, playing: false, mode };
    }
    case 'select_step':
      return {
        ...state,
        playing: false,
        mode: { kind: 'step', stepIndex: action.stepIndex },
      };
    case 'zoom_out':
      return { ...state, zoom: Math.max(ZOOM_MIN, state.zoom - ZOOM_STEP) };
    case 'zoom_in':
      return { ...state, zoom: Math.min(ZOOM_MAX, state.zoom + ZOOM_STEP) };
    case 'set_expanded':
      return state.expanded === action.expanded ? state : { ...state, expanded: action.expanded };
  }
}

export interface ResolvedDiagramView {
  readonly activeScenario: DiagramScenario;
  readonly steps: readonly DiagramStep[];
  readonly canStep: boolean;
  readonly activeStep: DiagramStep | undefined;
  readonly selectedNode: DiagramNode | undefined;
  readonly counterLabel: string;
  readonly activeNodeIds: ReadonlySet<string>;
  readonly activeEdgeIds: ReadonlySet<string>;
}

export function resolveDiagramView(spec: DiagramSpec, state: DiagramState): ResolvedDiagramView {
  const { mode } = state;
  const activeScenario = spec.scenarios[state.scenarioIndex] ?? spec.scenarios[0];
  const steps = activeScenario.steps;
  const canStep = steps.length > 1;
  const activeStep = mode.kind === 'step' ? steps[mode.stepIndex] : undefined;
  const selectedNode =
    mode.kind === 'node' ? spec.nodes.find((node) => node.id === mode.nodeId) : undefined;
  const { activeNodeIds, activeEdgeIds } = computeActiveIds(
    spec,
    mode,
    activeStep,
    selectedNode,
  );
  const counterLabel = mode.kind === 'step' ? `${mode.stepIndex + 1} / ${steps.length}` : 'Flow';

  return {
    activeScenario,
    steps,
    canStep,
    activeStep,
    selectedNode,
    counterLabel,
    activeNodeIds,
    activeEdgeIds,
  };
}

export function computeActiveIds(
  spec: DiagramSpec,
  mode: InteractionMode,
  activeStep: DiagramStep | undefined,
  selectedNode: DiagramNode | undefined,
): { readonly activeNodeIds: ReadonlySet<string>; readonly activeEdgeIds: ReadonlySet<string> } {
  const activeNodeIds = new Set<string>();
  const activeEdgeIds = new Set<string>();

  if (mode.kind === 'step' && activeStep) {
    for (const id of activeStep.activeNodes) activeNodeIds.add(id);
    for (const id of activeStep.activeEdges) activeEdgeIds.add(id);
  } else if (mode.kind === 'node' && selectedNode) {
    activeNodeIds.add(selectedNode.id);
    for (const edge of spec.edges) {
      if (edge.from === selectedNode.id || edge.to === selectedNode.id) {
        activeEdgeIds.add(edge.id);
        activeNodeIds.add(edge.from);
        activeNodeIds.add(edge.to);
      }
    }
  }

  return { activeNodeIds, activeEdgeIds };
}

export function useReducedMotion(): boolean {
  const [reducedMotion, setReducedMotion] = useState(false);

  useEffect(() => {
    const mediaQuery = window.matchMedia('(prefers-reduced-motion: reduce)');
    setReducedMotion(mediaQuery.matches);
    const onChange = (event: MediaQueryListEvent) => setReducedMotion(event.matches);
    mediaQuery.addEventListener('change', onChange);
    return () => mediaQuery.removeEventListener('change', onChange);
  }, []);

  return reducedMotion;
}

export function useInViewport(ref: RefObject<HTMLElement | null>): boolean {
  const [isVisible, setIsVisible] = useState(true);

  useEffect(() => {
    const target = ref.current;
    if (!target || typeof IntersectionObserver === 'undefined') return;
    const observer = new IntersectionObserver(
      (entries) => {
        const entry = entries[0];
        if (entry) {
          setIsVisible(entry.isIntersecting);
        }
      },
      { threshold: 0.08 },
    );
    observer.observe(target);
    return () => observer.disconnect();
  }, [ref]);

  return isVisible;
}
