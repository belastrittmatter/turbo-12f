import { docsLlms } from '@/lib/source';

export const revalidate = false;

export async function GET() {
  const response = await docsLlms.serve('/llms-full.txt');
  if (!response) {
    throw new Error('Missing /llms-full.txt document');
  }
  return response;
}
