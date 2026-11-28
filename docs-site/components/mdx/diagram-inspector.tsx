'use client';

import type { DiagramNode, DiagramStep } from './diagrams/types';
import type { InteractionMode } from './use-diagram-state';

export interface DiagramInspectorProps {
  readonly mode: InteractionMode;
  readonly steps: readonly DiagramStep[];
  readonly activeStep: DiagramStep | undefined;
  readonly selectedNode: DiagramNode | undefined;
  readonly fallbackSummary: string;
  readonly hasMultipleScenarios: boolean;
  readonly onSelectStep: (index: number) => void;
  readonly onClearSelection: () => void;
}

export function DiagramInspector({
  mode,
  steps,
  activeStep,
  selectedNode,
  fallbackSummary,
  hasMultipleScenarios,
  onSelectStep,
  onClearSelection,
}: DiagramInspectorProps) {
  if (mode.kind === 'step' && activeStep) {
    return (
      <div className="border-t border-fd-border bg-fd-card px-4 py-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-xs font-semibold text-fd-foreground">{activeStep.title}</span>
            {activeStep.codeRef ? (
              <code className="rounded bg-fd-secondary px-1.5 py-0.5 font-mono text-[11px] text-fd-muted-foreground">
                {activeStep.codeRef}
              </code>
            ) : null}
          </div>
          {steps.length > 1 ? (
            <div className="flex items-center" role="group" aria-label="Step selector">
              {steps.map((step, index) => {
                const current = index === mode.stepIndex;
                return (
                  <button
                    key={step.id}
                    type="button"
                    onClick={() => onSelectStep(index)}
                    aria-label={`Step ${index + 1}: ${step.title}`}
                    aria-current={current ? 'step' : undefined}
                    className="group inline-flex h-6 items-center px-1"
                  >
                    <span
                      className={`block h-2 rounded-full transition-all duration-150 ${
                        current
                          ? 'w-5 bg-fd-primary'
                          : 'w-2 bg-fd-border group-hover:bg-fd-muted-foreground'
                      }`}
                    />
                  </button>
                );
              })}
            </div>
          ) : null}
        </div>
        <p className="mt-1 text-xs leading-relaxed text-fd-muted-foreground">
          {activeStep.description}
        </p>
      </div>
    );
  }

  if (mode.kind === 'node' && selectedNode) {
    return (
      <div className="border-t border-fd-border bg-fd-card px-4 py-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-xs font-semibold text-fd-foreground">{selectedNode.title}</span>
            {selectedNode.badge ? (
              <span className="rounded border border-fd-border bg-fd-background px-1.5 py-0.5 font-mono text-[10px] text-fd-muted-foreground">
                {selectedNode.badge}
              </span>
            ) : null}
            {selectedNode.codeRef ? (
              <code className="rounded bg-fd-secondary px-1.5 py-0.5 font-mono text-[11px] text-fd-muted-foreground">
                {selectedNode.codeRef}
              </code>
            ) : null}
          </div>
          <button
            type="button"
            onClick={onClearSelection}
            className="font-mono text-[11px] text-fd-primary hover:underline"
          >
            Show all
          </button>
        </div>
        <p className="mt-1 text-xs leading-relaxed text-fd-muted-foreground">
          {selectedNode.description}
        </p>
      </div>
    );
  }

  return (
    <div className="flex flex-wrap items-center justify-between gap-2 border-t border-fd-border bg-fd-card px-4 py-2.5 text-xs text-fd-muted-foreground">
      <p className="leading-relaxed">{fallbackSummary}</p>
      <span className="font-mono text-[11px] text-fd-muted-foreground">
        {steps.length > 1
          ? 'Click any node or press Play'
          : hasMultipleScenarios
            ? 'Click any node or scenario pill'
            : 'Click any node to inspect'}
      </span>
    </div>
  );
}
