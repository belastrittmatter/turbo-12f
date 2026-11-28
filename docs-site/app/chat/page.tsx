import type { Metadata } from 'next';
import { DocsChatWorkspace } from '@/components/docs-chat-workspace';

export const metadata: Metadata = {
  title: 'Docs Assistant',
  description:
    'Full-page docs-grounded assistant for turbo-12f with citations and multi-turn threads.',
};

export default function ChatPage() {
  return <DocsChatWorkspace />;
}
