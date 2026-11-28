import type { ResolvedEdgeGeometry } from './geometry';
import { TONE_STYLES } from './theme';
import type { DiagramEdge, DiagramMotion } from './types';

interface SvgEdgeProps {
  readonly edge: DiagramEdge;
  readonly resolved: ResolvedEdgeGeometry;
  readonly idPrefix: string;
  readonly isAmbient: boolean;
  readonly isActive: boolean;
  readonly motion: DiagramMotion;
}

export function SvgEdge({
  edge,
  resolved,
  idPrefix,
  isAmbient,
  isActive,
  motion,
}: SvgEdgeProps) {
  const toneKey = edge.tone ?? (isActive ? 'primary' : 'default');
  const tone = TONE_STYLES[toneKey];
  const participates = isActive || (isAmbient && edge.ambient !== false);
  const shouldFlow = participates && motion !== 'static';
  const showParticle = participates && motion === 'running';
  const flowColor = toneKey === 'default' ? 'var(--diagram-primary)' : tone.edge;
  const opacity = isAmbient ? 0.8 : isActive ? 0.98 : 0.24;
  const particleDur = `${edge.durationS ?? (isActive ? 1.75 : 2.8)}s`;
  const box = resolved.labelBox;

  return (
    <g
      style={{
        opacity,
        transition: 'opacity 220ms cubic-bezier(0.16, 1, 0.3, 1)',
      }}
    >
      <path
        d={resolved.path}
        fill="none"
        stroke={tone.edge}
        strokeWidth={isActive ? 2 : 1.35}
        markerEnd={`url(#${idPrefix}-arrow-${toneKey})`}
      />
      {shouldFlow ? (
        <path
          d={resolved.path}
          fill="none"
          stroke={flowColor}
          strokeWidth={isActive ? 2.1 : 1.5}
          strokeOpacity={isActive ? 0.92 : 0.45}
          className={motion === 'paused' ? 'diagram-edge-flow diagram-edge-flow-paused' : 'diagram-edge-flow'}
        />
      ) : null}
      {showParticle ? (
        <g>
          <circle r="6" fill={flowColor} opacity="0.28" />
          <circle r="3.4" fill={flowColor} />
          <animateMotion dur={particleDur} repeatCount="indefinite" path={resolved.path} />
        </g>
      ) : null}
      {box && edge.label ? (
        <g>
          <rect
            x={box.x}
            y={box.y}
            width={box.width}
            height={box.height}
            rx={9}
            fill="var(--diagram-pill-bg)"
            stroke={isActive ? tone.edge : 'var(--diagram-node-border)'}
            strokeWidth={1}
          />
          <text
            x={box.cx}
            y={box.cy + 3.5}
            textAnchor="middle"
            fill={isActive && toneKey !== 'default' ? tone.text : 'var(--color-fd-muted-foreground)'}
            fontSize={9.5}
            fontWeight={500}
            style={{ fontFamily: 'var(--font-mono)' }}
          >
            {edge.label}
          </text>
        </g>
      ) : null}
    </g>
  );
}
