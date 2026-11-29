'use client';

import {
  ChevronLeft,
  ChevronRight,
  Maximize2,
  Pause,
  Play,
  RotateCcw,
  X,
  ZoomIn,
  ZoomOut,
} from 'lucide-react';
import { ZOOM_MAX, ZOOM_MIN } from './use-diagram-state';

const toolbarBtn =
  'inline-flex h-7 items-center justify-center rounded-md border border-fd-border bg-fd-background text-fd-foreground transition-colors hover:bg-fd-accent disabled:pointer-events-none disabled:opacity-40';

export interface DiagramHeaderProps {
  readonly title: string;
  readonly playing: boolean;
  readonly canStep: boolean;
  readonly counterLabel: string;
  readonly zoom: number;
  readonly expanded: boolean;
  readonly onTogglePlay: () => void;
  readonly onPrevStep: () => void;
  readonly onNextStep: () => void;
  readonly onReset: () => void;
  readonly onZoomOut: () => void;
  readonly onZoomIn: () => void;
  readonly onToggleExpand: () => void;
}

export function DiagramHeader({
  title,
  playing,
  canStep,
  counterLabel,
  zoom,
  expanded,
  onTogglePlay,
  onPrevStep,
  onNextStep,
  onReset,
  onZoomOut,
  onZoomIn,
  onToggleExpand,
}: DiagramHeaderProps) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 border-b border-fd-border px-4 py-3">
      <p className="min-w-0 font-sans text-lg font-semibold tracking-[-0.02em] leading-snug text-fd-foreground">{title}</p>
      <div className="flex flex-wrap items-center gap-1.5 font-mono text-xs text-fd-muted-foreground">
        <div className="flex items-center gap-1">
          <button
            type="button"
            disabled={!canStep}
            onClick={onTogglePlay}
            aria-label={playing ? 'Pause diagram playback' : 'Play diagram steps'}
            className={`${toolbarBtn} gap-1 px-2`}
          >
            {playing ? <Pause className="h-3 w-3" /> : <Play className="h-3 w-3" />}
            <span>{playing ? 'Pause' : 'Play'}</span>
          </button>
          <button
            type="button"
            disabled={!canStep}
            onClick={onPrevStep}
            aria-label="Previous step"
            className={`${toolbarBtn} w-7`}
          >
            <ChevronLeft className="h-3.5 w-3.5" />
          </button>
          <span className="min-w-[3.25rem] text-center text-[11px] tabular-nums text-fd-muted-foreground">
            {counterLabel}
          </span>
          <button
            type="button"
            disabled={!canStep}
            onClick={onNextStep}
            aria-label="Next step"
            className={`${toolbarBtn} w-7`}
          >
            <ChevronRight className="h-3.5 w-3.5" />
          </button>
          <button
            type="button"
            onClick={onReset}
            aria-label="Reset diagram view"
            className={`${toolbarBtn} gap-1 px-2`}
          >
            <RotateCcw className="h-3 w-3" />
            <span>Reset</span>
          </button>
        </div>
        <div className="flex items-center gap-1 border-l border-fd-border pl-1.5">
          <button
            type="button"
            onClick={onZoomOut}
            disabled={zoom <= ZOOM_MIN}
            aria-label="Zoom out diagram"
            className={`${toolbarBtn} w-7`}
          >
            <ZoomOut className="h-3.5 w-3.5" />
          </button>
          <span className="min-w-[2.75rem] text-center text-[11px] tabular-nums text-fd-muted-foreground">
            {zoom}%
          </span>
          <button
            type="button"
            onClick={onZoomIn}
            disabled={zoom >= ZOOM_MAX}
            aria-label="Zoom in diagram"
            className={`${toolbarBtn} w-7`}
          >
            <ZoomIn className="h-3.5 w-3.5" />
          </button>
          <button
            type="button"
            onClick={onToggleExpand}
            aria-label={expanded ? 'Close expanded diagram' : 'Expand diagram'}
            className={`${toolbarBtn} gap-1 px-2.5`}
          >
            {expanded ? <X className="h-3.5 w-3.5" /> : <Maximize2 className="h-3 w-3" />}
            <span>{expanded ? 'Close' : 'Expand'}</span>
          </button>
        </div>
      </div>
    </div>
  );
}
