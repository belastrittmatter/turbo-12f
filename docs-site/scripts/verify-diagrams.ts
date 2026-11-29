import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import {
  type Box,
  type EdgeLabelBox,
  VIEWBOX_PADDING,
  ZONE_HEADER_CLEARANCE,
  getZoneHeaderBox,
  resolveEdgeGeometry,
} from '../components/mdx/diagrams/geometry';
import { diagrams, isDiagramId } from '../components/mdx/diagrams/index';
import type { DiagramNode, DiagramSpec } from '../components/mdx/diagrams/types';
import { walkMdx } from './lib/walk-mdx';

function rectsOverlap(a: Box, b: Box, pad = 0): boolean {
  return (
    a.x < b.x + b.width + pad &&
    a.x + a.width + pad > b.x &&
    a.y < b.y + b.height + pad &&
    a.y + a.height + pad > b.y
  );
}

function buildCodeRefPattern(repoRoot: string): RegExp {
  const prefixes = new Set<string>(['factory/', 'docs/']);
  const candidateFactory = path.join(repoRoot, 'factory');
  const rootToScan = fs.existsSync(candidateFactory) ? candidateFactory : repoRoot;
  for (const entry of fs.readdirSync(rootToScan, { withFileTypes: true })) {
    if (entry.isDirectory() && !entry.name.startsWith('.')) {
      prefixes.add(`${entry.name}/`);
    }
  }
  const alternation = [...prefixes]
    .sort()
    .map((prefix) => prefix.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
    .join('|');
  return new RegExp(`(?:${alternation})[A-Za-z0-9_./-]+`, 'g');
}

function checkCodeRef(
  repoRoot: string,
  owner: string,
  codeRef: string | undefined,
  codeRefPattern: RegExp,
  errors: string[],
) {
  if (!codeRef) return;
  const matches = [...codeRef.matchAll(codeRefPattern)];
  if (matches.length === 0 && codeRef.includes('/')) {
    errors.push(`${owner}: codeRef "${codeRef}" matched no recognized path prefix`);
    return;
  }
  for (const match of matches) {
    const clean = match[0].replace(/[.,:;*)]+$/, '');
    if (clean.includes('*') || clean.includes('<')) continue;
    const fromRepo = path.join(repoRoot, clean);
    const fromStripped = path.join(repoRoot, clean.replace(/^factory\//, ''));
    const fromFactory = path.join(repoRoot, 'factory', clean);
    if (!fs.existsSync(fromRepo) && !fs.existsSync(fromStripped) && !fs.existsSync(fromFactory)) {
      errors.push(`${owner}: codeRef path does not exist "${clean}"`);
    }
  }
}

function verifyZones(key: string, spec: DiagramSpec, nodeMap: ReadonlyMap<string, DiagramNode>, errors: string[]) {
  const zoneIds = new Set<string>();
  for (const zone of spec.zones) {
    if (zoneIds.has(zone.id)) errors.push(`${key}: duplicate zone id ${zone.id}`);
    zoneIds.add(zone.id);
    if (zone.x < VIEWBOX_PADDING) errors.push(`${key}.${zone.id}: x=${zone.x} out of left bound`);
    if (zone.y < VIEWBOX_PADDING) errors.push(`${key}.${zone.id}: y=${zone.y} out of top bound`);
    if (zone.x + zone.width > spec.viewBox.width - VIEWBOX_PADDING) {
      errors.push(`${key}.${zone.id}: right edge exceeds viewBox width`);
    }
    if (zone.y + zone.height > spec.viewBox.height - VIEWBOX_PADDING) {
      errors.push(`${key}.${zone.id}: bottom edge exceeds viewBox height`);
    }
    for (const innerId of zone.innerNodes ?? []) {
      const inner = nodeMap.get(innerId);
      if (!inner) {
        errors.push(`${key}: zone ${zone.id} references unknown innerNode ${innerId}`);
        continue;
      }
      if (inner.y < zone.y + ZONE_HEADER_CLEARANCE) {
        errors.push(`${key}: node ${innerId} (y=${inner.y}) overlaps label of zone ${zone.id} (y=${zone.y})`);
      }
      if (
        inner.x < zone.x ||
        inner.x + inner.width > zone.x + zone.width ||
        inner.y + inner.height > zone.y + zone.height
      ) {
        errors.push(`${key}: node ${innerId} extends outside zone ${zone.id}`);
      }
    }
  }
}

function verifyNodes(
  key: string,
  spec: DiagramSpec,
  repoRoot: string,
  codeRefPattern: RegExp,
  errors: string[],
) {
  for (const node of spec.nodes) {
    if (node.x < VIEWBOX_PADDING) errors.push(`${key}.${node.id}: x=${node.x} out of left bound`);
    if (node.y < VIEWBOX_PADDING) errors.push(`${key}.${node.id}: y=${node.y} out of top bound`);
    if (node.x + node.width > spec.viewBox.width - VIEWBOX_PADDING) {
      errors.push(`${key}.${node.id}: right edge exceeds viewBox width`);
    }
    if (node.y + node.height > spec.viewBox.height - VIEWBOX_PADDING) {
      errors.push(`${key}.${node.id}: bottom edge exceeds viewBox height`);
    }

    const shape = node.shape ?? 'card';
    const estTitle = node.title.length * 7.1;
    const estSub = (node.subtitle?.length ?? 0) * 6.3;
    const estBadge = node.badge ? node.badge.length * 6.2 + 24 : 0;

    if (shape === 'decision') {
      if (estTitle > node.width * 0.78) {
        errors.push(`${key}.${node.id}: decision title "${node.title}" too wide (${estTitle.toFixed(1)} vs ${(node.width * 0.78).toFixed(1)})`);
      }
      if (estSub > node.width * 0.76) {
        errors.push(`${key}.${node.id}: decision subtitle "${node.subtitle}" too wide (${estSub.toFixed(1)} vs ${(node.width * 0.76).toFixed(1)})`);
      }
    } else if (shape === 'pill') {
      if (estTitle > node.width - 18) {
        errors.push(`${key}.${node.id}: pill title "${node.title}" too wide (${estTitle.toFixed(1)} vs ${node.width - 18})`);
      }
      if (estSub > node.width - 16) {
        errors.push(`${key}.${node.id}: pill subtitle "${node.subtitle}" too wide (${estSub.toFixed(1)} vs ${node.width - 16})`);
      }
    } else {
      if (estTitle + estBadge > node.width - 20) {
        errors.push(`${key}.${node.id}: title+badge "${node.title}"+"${node.badge ?? ''}" (${(estTitle + estBadge).toFixed(1)}) > ${node.width - 20}`);
      }
      if (estSub > node.width - 20) {
        errors.push(`${key}.${node.id}: subtitle "${node.subtitle}" (${estSub.toFixed(1)}) > ${node.width - 20}`);
      }
    }

    checkCodeRef(repoRoot, `${key}.${node.id}`, node.codeRef, codeRefPattern, errors);
  }

  for (let i = 0; i < spec.nodes.length; i += 1) {
    for (let j = i + 1; j < spec.nodes.length; j += 1) {
      if (rectsOverlap(spec.nodes[i], spec.nodes[j], 4)) {
        errors.push(`${key}: overlapping nodes ${spec.nodes[i].id} and ${spec.nodes[j].id}`);
      }
    }
  }
}

function verifyEdges(
  key: string,
  spec: DiagramSpec,
  nodeMap: ReadonlyMap<string, DiagramNode>,
  edgeIds: Set<string>,
  errors: string[],
) {
  const zoneHeaderRects: { readonly id: string; readonly rect: Box }[] = spec.zones.map((zone) => ({
    id: zone.id,
    rect: getZoneHeaderBox(zone),
  }));
  const labelBoxes: { readonly edgeId: string; readonly label: string; readonly box: EdgeLabelBox }[] = [];

  for (const edge of spec.edges) {
    if (edgeIds.has(edge.id)) errors.push(`${key}: duplicate edge id ${edge.id}`);
    edgeIds.add(edge.id);

    const fromNode = nodeMap.get(edge.from);
    const toNode = nodeMap.get(edge.to);
    if (!fromNode || !toNode) {
      errors.push(`${key}.${edge.id}: invalid endpoint ${edge.from} -> ${edge.to}`);
      continue;
    }

    const resolved = resolveEdgeGeometry(edge, fromNode, toNode);
    if (!resolved.path.startsWith('M ') || /NaN|Infinity/.test(resolved.path)) {
      errors.push(`${key}.${edge.id}: invalid SVG path "${resolved.path}"`);
    }

    if (resolved.labelBox && edge.label) {
      const box = resolved.labelBox;
      if (
        box.x < VIEWBOX_PADDING ||
        box.y < VIEWBOX_PADDING ||
        box.x + box.width > spec.viewBox.width - VIEWBOX_PADDING ||
        box.y + box.height > spec.viewBox.height - VIEWBOX_PADDING
      ) {
        errors.push(`${key}.${edge.id}: edge label "${edge.label}" exceeds viewBox bounds`);
      }
      for (const node of spec.nodes) {
        if (rectsOverlap(box, node, 2)) {
          errors.push(`${key}.${edge.id}: edge label "${edge.label}" overlaps node ${node.id}`);
        }
      }
      for (const zoneHeader of zoneHeaderRects) {
        if (rectsOverlap(box, zoneHeader.rect, 2)) {
          errors.push(
            `${key}.${edge.id}: edge label "${edge.label}" overlaps zone ${zoneHeader.id} header`,
          );
        }
      }
      for (const prior of labelBoxes) {
        if (rectsOverlap(box, prior.box, 2)) {
          errors.push(
            `${key}.${edge.id}: edge label "${edge.label}" overlaps edge ${prior.edgeId} label "${prior.label}"`,
          );
        }
      }
      labelBoxes.push({ edgeId: edge.id, label: edge.label, box });
    }
  }
}

function verifyScenarios(
  key: string,
  spec: DiagramSpec,
  nodeMap: ReadonlyMap<string, DiagramNode>,
  edgeIds: ReadonlySet<string>,
  repoRoot: string,
  codeRefPattern: RegExp,
  errors: string[],
) {
  const scenarioIds = new Set<string>();
  for (const scenario of spec.scenarios) {
    if (scenarioIds.has(scenario.id)) errors.push(`${key}: duplicate scenario id ${scenario.id}`);
    scenarioIds.add(scenario.id);
    const stepIds = new Set<string>();
    for (const step of scenario.steps) {
      if (stepIds.has(step.id)) errors.push(`${key}.${scenario.id}: duplicate step id ${step.id}`);
      stepIds.add(step.id);
      for (const nId of step.activeNodes) {
        if (!nodeMap.has(nId)) errors.push(`${key}.${step.id}: unknown activeNode ${nId}`);
      }
      for (const eId of step.activeEdges) {
        if (!edgeIds.has(eId)) errors.push(`${key}.${step.id}: unknown activeEdge ${eId}`);
      }
      checkCodeRef(repoRoot, `${key}.${step.id}`, step.codeRef, codeRefPattern, errors);
    }
  }
}

const docsRoot = path.resolve(import.meta.dirname, '..', 'content', 'docs');
const parentRepoRoot = path.resolve(import.meta.dirname, '..', '..', '..');
const standaloneRepoRoot = path.resolve(import.meta.dirname, '..', '..');
const repoRoot = fs.existsSync(path.join(parentRepoRoot, 'factory')) ? parentRepoRoot : standaloneRepoRoot;
const codeRefPattern = buildCodeRefPattern(repoRoot);
const mdxFiles = walkMdx(docsRoot);
const referencedNames = new Set<string>();
const errors: string[] = [];

for (const file of mdxFiles) {
  const raw = fs.readFileSync(file, 'utf8');
  const content = raw.replace(/```[\s\S]*?```/g, '').replace(/`[^`]*`/g, '');
  for (const match of content.matchAll(/<FactoryDiagram\s+[^>]*name=(?:"([^"]+)"|'([^']+)')/g)) {
    const name = match[1] ?? match[2];
    if (!name || !isDiagramId(name)) {
      errors.push(`Unknown diagram "${name ?? ''}" referenced in ${file}`);
    } else {
      referencedNames.add(name);
    }
  }
}

for (const key of Object.keys(diagrams)) {
  if (!referencedNames.has(key)) {
    errors.push(`Orphaned diagram "${key}" defined in components/mdx/diagrams but unused in content/docs`);
  }
}

for (const [key, spec] of Object.entries(diagrams)) {
  if (spec.id !== key) errors.push(`${key}: id mismatch ${spec.id}`);
  if (spec.title.trim().length === 0) errors.push(`${key}: empty title`);
  if (spec.summary.trim().length === 0) errors.push(`${key}: empty summary`);
  if (spec.viewBox.width < 300) errors.push(`${key}: viewBox width too small`);
  if (spec.viewBox.height < 200) errors.push(`${key}: viewBox height too small`);
  if (spec.scenarios.length < 1) errors.push(`${key}: missing scenarios`);

  const nodeMap = new Map(spec.nodes.map((node) => [node.id, node]));
  if (nodeMap.size !== spec.nodes.length) errors.push(`${key}: duplicate node IDs`);

  const edgeIds = new Set<string>();
  verifyZones(key, spec, nodeMap, errors);
  verifyNodes(key, spec, repoRoot, codeRefPattern, errors);
  verifyEdges(key, spec, nodeMap, edgeIds, errors);
  verifyScenarios(key, spec, nodeMap, edgeIds, repoRoot, codeRefPattern, errors);
}

assert.equal(errors.length, 0, `Diagram verification failed:\n${errors.join('\n')}`);
console.log(`Verified ${Object.keys(diagrams).length} diagrams across ${mdxFiles.length} MDX files.`);
