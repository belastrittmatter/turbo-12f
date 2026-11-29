import { source } from '@/lib/source';
import { DocsLayout } from 'fumadocs-ui/layouts/docs';
import { DocsFooter } from '@/components/docs-footer';
import { baseOptions, docsNavLinks } from '@/lib/layout.shared';

export default function Layout({ children }: LayoutProps<'/docs'>) {
  return (
    <>
      <DocsLayout tree={source.getPageTree()} {...baseOptions()} links={docsNavLinks}>
        {children}
      </DocsLayout>
      <DocsFooter />
    </>
  );
}
