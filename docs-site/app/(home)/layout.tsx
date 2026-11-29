import { DocsLayout } from 'fumadocs-ui/layouts/docs';
import { DocsFooter } from '@/components/docs-footer';
import { baseOptions, docsNavLinks } from '@/lib/layout.shared';
import { source } from '@/lib/source';

export default function Layout({ children }: LayoutProps<'/'>) {
  return (
    <>
      <DocsLayout tree={source.getPageTree()} {...baseOptions()} links={docsNavLinks}>
        {children}
      </DocsLayout>
      <DocsFooter />
    </>
  );
}
