'use client';

import { useId, useMemo } from 'react';
import { type ResolvedEdgeGeometry, getZoneHeaderBox, resolveEdgeGeometry } from './geometry';
import { SvgEdge } from './svg-edge';
import { SvgNode } from './svg-node';
import { TONE_STYLES } from './theme';
import type { DiagramEdge, DiagramMotion, DiagramNode, DiagramSpec } from './types';

export interface SvgCanvasProps {
  readonly spec: DiagramSpec;
  readonly isAmbient: boolean;
  readonly activeNodeIds: ReadonlySet<string>;
  readonly activeEdgeIds: ReadonlySet<string>;
  readonly selectedNodeId: string | null;
  readonly motion: DiagramMotion;
  readonly onSelectNode: (nodeId: string) => void;
}

export function SvgCanvas({
  spec,
  isAmbient,
  activeNodeIds,
  activeEdgeIds,
  selectedNodeId,
  motion,
  onSelectNode,
}: SvgCanvasProps) {
  const rawId = useId();
  const idPrefix = rawId.replace(/[^a-zA-Z0-9_-]/g, '');
  const gridId = `${idPrefix}-grid`;

  const resolvedEdges = useMemo(() => {
    const nodeMap = new Map<string, DiagramNode>();
    for (const node of spec.nodes) {
      nodeMap.set(node.id, node);
    }
    const items: { readonly edge: DiagramEdge; readonly resolved: ResolvedEdgeGeometry }[] = [];
    for (const edge of spec.edges) {
      const fromNode = nodeMap.get(edge.from);
      const toNode = nodeMap.get(edge.to);
      if (!fromNode || !toNode) continue;
      items.push({ edge, resolved: resolveEdgeGeometry(edge, fromNode, toNode) });
    }
    return items;
  }, [spec]);

  return (
    <svg
      viewBox={`0 0 ${spec.viewBox.width} ${spec.viewBox.height}`}
      className="block h-auto w-full select-none"
      role="group"
      aria-label={`${spec.title}. ${spec.summary}`}
    >
      <defs>
        <pattern id={gridId} width="18" height="18" patternUnits="userSpaceOnUse">
          <circle cx="1.5" cy="1.5" r="1" fill="var(--diagram-grid)" />
        </pattern>
        {Object.entries(TONE_STYLES).map(([toneKey, toneStyle]) => (
          <marker
            key={toneKey}
            id={`${idPrefix}-arrow-${toneKey}`}
            viewBox="0 0 10 10"
            refX="8.5"
            refY="5"
            markerWidth="6.5"
            markerHeight="6.5"
            orient="auto-start-reverse"
          >
            <path d="M 1 1.5 L 9 5 L 1 8.5 z" fill={toneStyle.edge} />
          </marker>
        ))}
      </defs>

      <rect
        x="0"
        y="0"
        width={spec.viewBox.width}
        height={spec.viewBox.height}
        fill="var(--diagram-surface)"
      />
      <rect
        x="0"
        y="0"
        width={spec.viewBox.width}
        height={spec.viewBox.height}
        fill={`url(#${gridId})`}
      />

      <g>
        {spec.zones.map((zone) => {
          const toneStyle = TONE_STYLES[zone.tone ?? 'default'];
          const innerActive =
            !isAmbient &&
            Boolean(zone.innerNodes?.some((nodeId) => activeNodeIds.has(nodeId)));
          const stroke =
            zone.tone && zone.tone !== 'default'
              ? toneStyle.stroke
              : innerActive
                ? 'var(--diagram-primary)'
                : 'var(--diagram-zone-border)';
          const fill =
            zone.tone && zone.tone !== 'default' ? toneStyle.fill : 'var(--diagram-zone-bg)';
          const strokeOpacity = innerActive ? 0.85 : zone.kind === 'ring' ? 0.55 : 0.7;
          const rx = zone.kind === 'ring' ? 16 : 12;
          const header = getZoneHeaderBox(zone);

          return (
            <g key={zone.id}>
              <rect
                x={zone.x}
                y={zone.y}
                width={zone.width}
                height={zone.height}
                rx={rx}
                fill={fill}
                fillOpacity={zone.kind === 'ring' ? 0.45 : 0.75}
                stroke={stroke}
                strokeWidth={innerActive ? 1.75 : 1.15}
                strokeOpacity={strokeOpacity}
                strokeDasharray={zone.kind === 'boundary' ? '6 4' : undefined}
              />
              <text
                x={header.textX}
                y={header.textY}
                fill={
                  zone.tone && zone.tone !== 'default'
                    ? toneStyle.text
                    : innerActive
                      ? 'var(--diagram-primary)'
                      : 'var(--color-fd-muted-foreground)'
                }
                fontSize={10}
                fontWeight={600}
                letterSpacing="0.08em"
                style={{ fontFamily: 'var(--font-mono)', textTransform: 'uppercase' }}
              >
                {zone.label}
              </text>
            </g>
          );
        })}
      </g>

      <g>
        {resolvedEdges.map(({ edge, resolved }) => (
          <SvgEdge
            key={edge.id}
            edge={edge}
            resolved={resolved}
            idPrefix={idPrefix}
            isAmbient={isAmbient}
            isActive={activeEdgeIds.has(edge.id)}
            motion={motion}
          />
        ))}
      </g>

      <g>
        {spec.nodes.map((node) => (
          <SvgNode
            key={node.id}
            node={node}
            isAmbient={isAmbient}
            isFocused={!isAmbient && activeNodeIds.has(node.id)}
            isSelected={selectedNodeId === node.id}
            motion={motion}
            onSelect={onSelectNode}
          />
        ))}
      </g>
    </svg>
  );
}
