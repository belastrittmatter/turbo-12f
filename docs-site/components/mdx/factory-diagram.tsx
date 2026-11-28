import { DiagramFrame } from './diagram-frame';
import { diagrams, isDiagramId } from './diagrams';

export function FactoryDiagram({ name, caption }: { readonly name: string; readonly caption?: string }) {
  if (!isDiagramId(name)) {
    throw new Error(`Unknown diagram: ${name}`);
  }
  return <DiagramFrame spec={diagrams[name]} caption={caption} />;
}
