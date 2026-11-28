'use client';

import { type Dispatch, useEffect, useReducer, useRef } from 'react';
import { DiagramHeader } from './diagram-header';
import { DiagramInspector } from './diagram-inspector';
import { SvgCanvas } from './diagrams/svg-canvas';
import type { DiagramMotion, DiagramSpec } from './diagrams/types';
import {
  type DiagramAction,
  type DiagramState,
  INITIAL_DIAGRAM_STATE,
  diagramReducer,
  resolveDiagramView,
  useInViewport,
  useReducedMotion,
} from './use-diagram-state';

interface DiagramSurfaceProps {
  readonly spec: DiagramSpec;
  readonly state: DiagramState;
  readonly motion: DiagramMotion;
  readonly inDialog: boolean;
  readonly caption?: string;
  readonly dispatch: Dispatch<DiagramAction>;
}

function DiagramSurface({
  spec,
  state,
  motion,
  inDialog,
  caption,
  dispatch,
}: DiagramSurfaceProps) {
  const { steps, canStep, activeStep, selectedNode, counterLabel, activeNodeIds, activeEdgeIds } =
    resolveDiagramView(spec, state);

  return (
    <>
      <DiagramHeader
        title={spec.title}
        playing={state.playing}
        canStep={canStep}
        counterLabel={counterLabel}
        zoom={state.zoom}
        expanded={inDialog}
        onTogglePlay={() => dispatch({ type: 'toggle_play' })}
        onPrevStep={() => dispatch({ type: 'prev_step' })}
        onNextStep={() => dispatch({ type: 'next_step' })}
        onReset={() => dispatch({ type: 'reset' })}
        onZoomOut={() => dispatch({ type: 'zoom_out' })}
        onZoomIn={() => dispatch({ type: 'zoom_in' })}
        onToggleExpand={() => dispatch({ type: 'set_expanded', expanded: !inDialog })}
      />
      {spec.scenarios.length > 1 ? (
        <div className="flex flex-wrap items-center gap-1.5 border-b border-fd-border bg-fd-card px-4 py-2">
          {spec.scenarios.map((scenario, index) => {
            const isCurrent = index === state.scenarioIndex && state.mode.kind === 'step';
            return (
              <button
                key={scenario.id}
                type="button"
                onClick={() => dispatch({ type: 'select_scenario', index })}
                aria-pressed={isCurrent}
                className={`rounded-full border px-2.5 py-0.5 font-mono text-[11px] transition-colors ${
                  isCurrent
                    ? 'border-fd-primary bg-fd-accent text-fd-primary'
                    : 'border-fd-border bg-fd-background text-fd-muted-foreground hover:bg-fd-accent/50 hover:text-fd-foreground'
                }`}
              >
                {scenario.label}
              </button>
            );
          })}
        </div>
      ) : null}
      <div
        className={
          inDialog
            ? 'flex-1 overflow-auto bg-[var(--diagram-surface)] p-4 sm:p-6'
            : 'overflow-x-auto bg-[var(--diagram-surface)] p-3 sm:p-4'
        }
      >
        <div
          className="origin-top-left transition-[width] duration-150"
          style={{ width: `${state.zoom}%` }}
        >
          <SvgCanvas
            spec={spec}
            isAmbient={state.mode.kind === 'ambient'}
            activeNodeIds={activeNodeIds}
            activeEdgeIds={activeEdgeIds}
            selectedNodeId={selectedNode?.id ?? null}
            motion={motion}
            onSelectNode={(nodeId) => dispatch({ type: 'select_node', nodeId })}
          />
        </div>
      </div>
      <DiagramInspector
        mode={state.mode}
        steps={steps}
        activeStep={activeStep}
        selectedNode={selectedNode}
        fallbackSummary={caption ?? spec.summary}
        hasMultipleScenarios={spec.scenarios.length > 1}
        onSelectStep={(stepIndex) => dispatch({ type: 'select_step', stepIndex })}
        onClearSelection={() => dispatch({ type: 'reset' })}
      />
    </>
  );
}

interface DiagramFrameProps {
  readonly spec: DiagramSpec;
  readonly caption?: string;
}

export function DiagramFrame({ spec, caption }: DiagramFrameProps) {
  const [state, dispatch] = useReducer(
    (prev: DiagramState, action: DiagramAction) => diagramReducer(prev, action, spec),
    INITIAL_DIAGRAM_STATE,
  );

  const figureRef = useRef<HTMLElement>(null);
  const dialogRef = useRef<HTMLDialogElement>(null);

  const reducedMotion = useReducedMotion();
  const isVisible = useInViewport(figureRef);

  const activeScenario = spec.scenarios[state.scenarioIndex] ?? spec.scenarios[0];
  const canStep = activeScenario.steps.length > 1;

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;
    if (state.expanded && !dialog.open) {
      dialog.showModal();
    } else if (!state.expanded && dialog.open) {
      dialog.close();
    }
  }, [state.expanded]);

  useEffect(() => {
    if (!state.playing || !canStep || (!isVisible && !state.expanded)) return;
    const timer = window.setInterval(() => {
      dispatch({ type: 'tick' });
    }, 2600);
    return () => window.clearInterval(timer);
  }, [state.playing, canStep, isVisible, state.expanded]);

  const motion: DiagramMotion = reducedMotion
    ? 'static'
    : !isVisible && !state.expanded
      ? 'paused'
      : 'running';

  return (
    <>
      <figure
        ref={figureRef}
        className="not-prose my-6 overflow-hidden rounded-xl border border-fd-border bg-fd-card"
      >
        {state.expanded ? (
          <div className="px-4 py-16 text-center font-mono text-xs text-fd-muted-foreground">
            Diagram open in dialog
          </div>
        ) : (
          <DiagramSurface
            spec={spec}
            state={state}
            motion={motion}
            inDialog={false}
            caption={caption}
            dispatch={dispatch}
          />
        )}
      </figure>

      <dialog
        ref={dialogRef}
        aria-label={spec.title}
        onClose={() => dispatch({ type: 'set_expanded', expanded: false })}
        onClick={(event) => {
          if (event.target === dialogRef.current) {
            dispatch({ type: 'set_expanded', expanded: false });
          }
        }}
        className="m-auto h-[90vh] w-[min(96vw,80rem)] max-w-none overflow-hidden rounded-xl border border-fd-border bg-fd-card p-0 text-fd-foreground shadow-2xl backdrop:bg-black/75 backdrop:backdrop-blur-xs open:flex open:flex-col"
      >
        {state.expanded ? (
          <DiagramSurface
            spec={spec}
            state={state}
            motion={motion}
            inDialog={true}
            caption={caption}
            dispatch={dispatch}
          />
        ) : null}
      </dialog>
    </>
  );
}
