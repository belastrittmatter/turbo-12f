import { loadAgentFiles } from '@/lib/agent-files';
import { AgentFilesViewer } from './agent-files-viewer';

export function AgentFilesPanel() {
  const files = loadAgentFiles();
  return <AgentFilesViewer files={files} />;
}
