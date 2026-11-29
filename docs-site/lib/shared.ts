import { createGetUrl } from 'fumadocs-core/source';

export const appName = 'turbo-12f';
export const docsRoute = '/docs';
export const docsImageRoute = '/og/docs';

export const gitConfig = {
  user: 'huyhuyhuy8s',
  repo: 'turbo-12f',
  branch: 'main',
};

const getImageUrl = createGetUrl(docsImageRoute);

export function getPageImageUrl(page: { slugs: string[] }) {
  const segments = [...page.slugs, 'image.png'];

  return { segments, url: getImageUrl(segments) };
}
