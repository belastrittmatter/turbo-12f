import type { DiagramTone } from './types';

export interface ToneStyle {
  readonly stroke: string;
  readonly fill: string;
  readonly text: string;
  readonly edge: string;
}

export const TONE_STYLES: Readonly<Record<DiagramTone, ToneStyle>> = {
  default: {
    stroke: 'var(--diagram-node-border)',
    fill: 'var(--diagram-node)',
    text: 'var(--color-fd-foreground)',
    edge: 'var(--diagram-edge)',
  },
  muted: {
    stroke: 'var(--diagram-node-border)',
    fill: 'var(--diagram-node-muted)',
    text: 'var(--color-fd-muted-foreground)',
    edge: 'var(--diagram-edge)',
  },
  primary: {
    stroke: 'var(--diagram-primary)',
    fill: 'var(--diagram-primary-bg)',
    text: 'var(--diagram-primary)',
    edge: 'var(--diagram-primary)',
  },
  info: {
    stroke: 'var(--diagram-info)',
    fill: 'var(--diagram-info-bg)',
    text: 'var(--diagram-info)',
    edge: 'var(--diagram-info)',
  },
  success: {
    stroke: 'var(--diagram-success)',
    fill: 'var(--diagram-success-bg)',
    text: 'var(--diagram-success)',
    edge: 'var(--diagram-success)',
  },
  warning: {
    stroke: 'var(--diagram-warning)',
    fill: 'var(--diagram-warning-bg)',
    text: 'var(--diagram-warning)',
    edge: 'var(--diagram-warning)',
  },
  error: {
    stroke: 'var(--diagram-error)',
    fill: 'var(--diagram-error-bg)',
    text: 'var(--diagram-error)',
    edge: 'var(--diagram-error)',
  },
};
