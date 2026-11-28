import { HomeLayout } from 'fumadocs-ui/layouts/home';
import { baseOptions, homeLinks } from '@/lib/layout.shared';

export default function Layout({ children }: LayoutProps<'/chat'>) {
  return (
    <HomeLayout {...baseOptions()} links={homeLinks}>
      {children}
    </HomeLayout>
  );
}
