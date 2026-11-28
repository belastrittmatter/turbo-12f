import { type LlmsPageInfo, renderLlmsTxt } from './llms-guide';
import { source } from './source';

export function buildLlmsTxt(): string {
  const pageMap = new Map<string, LlmsPageInfo>();
  for (const page of source.getPages()) {
    const slug = page.slugs.length > 0 ? page.slugs.join('/') : 'index';
    pageMap.set(slug, {
      slug,
      title: page.data.title,
      description: page.data.description,
    });
  }
  return renderLlmsTxt({ mode: 'hosted', pageMap });
}
