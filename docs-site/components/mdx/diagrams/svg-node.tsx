import { getDecisionPoints } from './geometry';
import { TONE_STYLES } from './theme';
import type { DiagramMotion, DiagramNode } from './types';

interface SvgNodeProps {
  readonly node: DiagramNode;
  readonly isAmbient: boolean;
  readonly isFocused: boolean;
  readonly isSelected: boolean;
  readonly motion: DiagramMotion;
  readonly onSelect: (nodeId: string) => void;
}

export function SvgNode({
  node,
  isAmbient,
  isFocused,
  isSelected,
  motion,
  onSelect,
}: SvgNodeProps) {
  const shape = node.shape ?? 'card';
  const nodeTone = node.tone ?? 'default';
  const tone = TONE_STYLES[nodeTone];
  const cx = node.x + node.width / 2;
  const cy = node.y + node.height / 2;
  const useFocusedDefault = isFocused && nodeTone === 'default';
  const fill = useFocusedDefault ? 'var(--diagram-primary-bg)' : tone.fill;
  const stroke = useFocusedDefault ? 'var(--diagram-primary)' : tone.stroke;
  const strokeWidth = isSelected ? 2.1 : isFocused ? 1.8 : 1.15;
  const rx = shape === 'pill' ? node.height / 2 : 8;
  const beaconColor = nodeTone === 'default' || nodeTone === 'muted' ? 'var(--diagram-primary)' : tone.stroke;
  const beaconX = shape === 'decision' ? cx : node.x + node.width - 10;
  const beaconY = node.y + 10;
  const opacity = isAmbient || isFocused ? 1 : 0.5;
  const badgeText = useFocusedDefault ? 'var(--diagram-primary)' : tone.text;

  return (
    <g
      role="button"
      tabIndex={0}
      aria-pressed={isSelected}
      aria-label={`${node.title}${node.subtitle ? `. ${node.subtitle}` : ''}`}
      onClick={() => onSelect(node.id)}
      onKeyDown={(event) => {
        if (event.key === 'Enter' || event.key === ' ') {
          event.preventDefault();
          onSelect(node.id);
        }
      }}
      style={{
        opacity,
        transition: 'opacity 220ms cubic-bezier(0.16, 1, 0.3, 1)',
      }}
      className="cursor-pointer focus:outline-none [&:focus-visible_.diagram-focus-ring]:opacity-100"
    >
      {shape === 'decision' ? (
        <>
          <polygon
            points={getDecisionPoints(node)}
            fill={fill}
            stroke={stroke}
            strokeWidth={strokeWidth}
          />
          <polygon
            points={getDecisionPoints(node)}
            fill="none"
            stroke="var(--diagram-primary)"
            strokeWidth={2.5}
            className="diagram-focus-ring opacity-0 transition-opacity duration-150"
          />
        </>
      ) : (
        <>
          <rect
            x={node.x}
            y={node.y}
            width={node.width}
            height={node.height}
            rx={rx}
            fill={fill}
            stroke={stroke}
            strokeWidth={strokeWidth}
          />
          <rect
            x={node.x - 3}
            y={node.y - 3}
            width={node.width + 6}
            height={node.height + 6}
            rx={rx + 2}
            fill="none"
            stroke="var(--diagram-primary)"
            strokeWidth={2}
            className="diagram-focus-ring opacity-0 transition-opacity duration-150"
          />
        </>
      )}

      {shape === 'decision' || shape === 'pill' ? (
        <>
          <text
            x={cx}
            y={node.subtitle ? cy - 3 : cy + 4}
            textAnchor="middle"
            fill="var(--color-fd-foreground)"
            fontSize={shape === 'decision' ? 11.5 : 12.5}
            fontWeight={600}
            style={{ fontFamily: 'var(--font-sans)' }}
          >
            {node.title}
          </text>
          {node.subtitle ? (
            <text
              x={cx}
              y={cy + 13}
              textAnchor="middle"
              fill="var(--color-fd-muted-foreground)"
              fontSize={10}
              style={{ fontFamily: 'var(--font-mono)' }}
            >
              {node.subtitle}
            </text>
          ) : null}
        </>
      ) : (
        <>
          <text
            x={node.x + 12}
            y={node.subtitle ? node.y + 22 : cy + 4.5}
            textAnchor="start"
            fill="var(--color-fd-foreground)"
            fontSize={12.5}
            fontWeight={600}
            style={{ fontFamily: 'var(--font-sans)' }}
          >
            {node.title}
          </text>
          {node.badge ? (
            <text
              x={node.x + node.width - (isFocused ? 20 : 12)}
              y={node.subtitle ? node.y + 20.5 : cy + 3.5}
              textAnchor="end"
              fill={badgeText}
              fontSize={10}
              fontWeight={500}
              style={{ fontFamily: 'var(--font-mono)' }}
            >
              {node.badge}
            </text>
          ) : null}
          {node.subtitle ? (
            <text
              x={node.x + 12}
              y={node.y + 40}
              textAnchor="start"
              fill="var(--color-fd-muted-foreground)"
              fontSize={10.5}
              style={{ fontFamily: 'var(--font-mono)' }}
            >
              {node.subtitle}
            </text>
          ) : null}
        </>
      )}

      {isFocused ? (
        <circle
          cx={beaconX}
          cy={beaconY}
          r={3.5}
          fill={beaconColor}
          className={motion === 'paused' ? 'diagram-beacon diagram-edge-flow-paused' : 'diagram-beacon'}
        />
      ) : null}
    </g>
  );
}
