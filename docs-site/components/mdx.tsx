import { Accordion, Accordions } from 'fumadocs-ui/components/accordion';
import { File, Files, Folder } from 'fumadocs-ui/components/files';
import { Step, Steps } from 'fumadocs-ui/components/steps';
import * as TabsComponents from 'fumadocs-ui/components/tabs';
import defaultMdxComponents from 'fumadocs-ui/mdx';
import type { MDXComponents } from 'mdx/types';
import { AgentFilesPanel } from './mdx/agent-files-panel';
import { Checkpoint } from './mdx/checkpoint';
import { CompareCard, CompareGrid } from './mdx/compare-grid';
import { FactoryDiagram } from './mdx/factory-diagram';
import { StageItem, StageStrip } from './mdx/stage-strip';
import { Takeaway } from './mdx/takeaway';

export function getMDXComponents(components?: MDXComponents) {
  return {
    ...defaultMdxComponents,
    ...TabsComponents,
    Accordion,
    Accordions,
    AgentContextFiles: AgentFilesPanel,
    Checkpoint,
    CompareCard,
    CompareGrid,
    File,
    Files,
    Folder,
    StageItem,
    StageStrip,
    Step,
    Steps,
    Takeaway,
    FactoryDiagram,
    ...components,
  } satisfies MDXComponents;
}
