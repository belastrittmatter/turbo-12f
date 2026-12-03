import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { spawn } from 'node:child_process';

interface DocsChatJobDoc {
  status: string;
  prompt?: string;
  model?: string;
  thinking?: string;
  rawText?: string;
  error?: string;
  createdAt?: string;
  updatedAt?: string;
}

const REPLY_SCHEMA = {
  type: 'object',
  properties: {
    status: { type: 'string', enum: ['answered', 'out_of_scope', 'not_in_docs'] },
    answer: { type: 'string' },
    citations: {
      type: 'array',
      items: {
        type: 'object',
        properties: {
          url: { type: 'string' },
          heading: { type: 'string' },
          quote: { type: 'string' },
        },
        required: ['url', 'heading', 'quote'],
      },
    },
  },
  required: ['status', 'answer', 'citations'],
};

function neonEndpoint(dbUrl: string): string {
  const u = new URL(dbUrl);
  if (!u.hostname) {
    throw new Error('DATABASE_URL has no hostname');
  }
  return `https://${u.hostname}/sql`;
}

async function neonSQL(
  dbUrl: string,
  query: string,
  params: (string | null)[],
): Promise<{ rows: (string | null)[][] }> {
  const res = await fetch(neonEndpoint(dbUrl), {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'Neon-Connection-String': dbUrl,
      'Neon-Raw-Text-Output': 'true',
      'Neon-Array-Mode': 'true',
    },
    body: JSON.stringify({ query, params }),
  });

  const text = await res.text();
  if (!res.ok) {
    throw new Error(`Neon SQL failed (${res.status}): ${text.slice(0, 300)}`);
  }
  const parsed = JSON.parse(text) as { rows?: (string | null)[][] };
  return { rows: parsed.rows ?? [] };
}

async function loadJob(dbUrl: string, jobId: string): Promise<DocsChatJobDoc> {
  const { rows } = await neonSQL(
    dbUrl,
    `SELECT doc::text FROM documents WHERE kind = 'docs_chat_job' AND key = $1`,
    [jobId],
  );
  const raw = rows[0]?.[0];
  if (!raw) {
    throw new Error(`docs_chat_job ${jobId} not found`);
  }
  return JSON.parse(raw) as DocsChatJobDoc;
}

async function saveJob(dbUrl: string, jobId: string, doc: DocsChatJobDoc): Promise<void> {
  await neonSQL(
    dbUrl,
    `INSERT INTO documents (kind, key, doc, rev, updated_at)
     VALUES ('docs_chat_job', $1, $2::jsonb, 1, now())
     ON CONFLICT (kind, key) DO UPDATE
       SET doc = EXCLUDED.doc,
           rev = documents.rev + 1,
           updated_at = now()`,
    [jobId, JSON.stringify(doc)],
  );
}

function mapEffort(thinking: string): string {
  const t = thinking.trim().toLowerCase();
  if (t === 'low' || t === 'medium' || t === 'high') {
    return t;
  }
  return 'medium';
}

function runAgy(opts: {
  prompt: string;
  model: string;
  thinking: string;
  workDir: string;
  schemaPath: string;
}): Promise<string> {
  return new Promise((resolve, reject) => {
    const argv = [
      '--input-format',
      'stream-json',
      '--output-format',
      'stream-json',
      '--json-schema',
      opts.schemaPath,
      '--disable-slash-commands',
      '--model',
      opts.model,
    ];
    const effort = mapEffort(opts.thinking);
    if (effort) {
      argv.push('--effort', effort);
    }
    argv.push('-p=');

    const child = spawn('agy', argv, {
      cwd: opts.workDir,
      stdio: ['pipe', 'pipe', 'pipe'],
    });

    let buf = '';
    let resultText = '';
    let resultErr = '';
    let stderr = '';

    child.stdout.on('data', (chunk: Buffer) => {
      buf += chunk.toString('utf8');
      while (true) {
        const nl = buf.indexOf('\n');
        if (nl < 0) break;
        const line = buf.slice(0, nl).trim();
        buf = buf.slice(nl + 1);
        if (!line) continue;
        try {
          const frame = JSON.parse(line) as {
            event?: string;
            result?: {
              status?: string;
              error?: string;
              response?: string;
              structured_output?: unknown;
            };
          };
          if (frame.event === 'result' && frame.result) {
            if (frame.result.status === 'ERROR') {
              resultErr = (frame.result.error ?? '').trim() || 'agy returned ERROR';
            } else if (frame.result.structured_output !== undefined && frame.result.structured_output !== null) {
              resultText =
                typeof frame.result.structured_output === 'string'
                  ? frame.result.structured_output.trim()
                  : JSON.stringify(frame.result.structured_output);
            } else if (typeof frame.result.response === 'string' && frame.result.response.trim()) {
              resultText = frame.result.response.trim();
            }
          }
        } catch {
          // Ignore non-JSON log lines.
        }
      }
    });

    child.stderr.on('data', (chunk: Buffer) => {
      if (stderr.length < 16384) {
        stderr += chunk.toString('utf8');
      }
    });

    child.on('error', (err) => reject(err));
    child.on('close', (code) => {
      if (buf.trim()) {
        try {
          const frame = JSON.parse(buf.trim()) as {
            event?: string;
            result?: {
              status?: string;
              error?: string;
              response?: string;
              structured_output?: unknown;
            };
          };
          if (frame.event === 'result' && frame.result) {
            if (frame.result.status === 'ERROR') {
              resultErr = (frame.result.error ?? '').trim() || 'agy returned ERROR';
            } else if (frame.result.structured_output !== undefined && frame.result.structured_output !== null) {
              resultText =
                typeof frame.result.structured_output === 'string'
                  ? frame.result.structured_output.trim()
                  : JSON.stringify(frame.result.structured_output);
            } else if (typeof frame.result.response === 'string' && frame.result.response.trim()) {
              resultText = frame.result.response.trim();
            }
          }
        } catch {
          // Ignore trailing non-JSON text.
        }
      }

      if (resultErr) {
        reject(new Error(resultErr));
        return;
      }
      if (resultText) {
        resolve(resultText);
        return;
      }
      reject(new Error(`agy exited (${code ?? 'unknown'}) with no result: ${stderr.trim().slice(0, 400)}`));
    });

    const userFrame = JSON.stringify({
      event: 'user',
      message: { content: opts.prompt },
    });
    child.stdin.write(`${userFrame}\n`);
    child.stdin.end();
  });
}

async function main(): Promise<void> {
  const dbUrl = process.env.T12_DOCS_DATABASE_URL?.trim() || process.env.DATABASE_URL?.trim() || '';
  const jobId = process.env.DOCS_CHAT_JOB_ID?.trim() || '';
  if (!dbUrl || !jobId) {
    throw new Error('T12_DOCS_DATABASE_URL (or DATABASE_URL) and DOCS_CHAT_JOB_ID are required');
  }

  let args: { model?: string; thinking?: string } = {};
  const rawArgs = process.env.DOCS_CHAT_ARGS_JSON?.trim() || '';
  if (rawArgs) {
    try {
      args = JSON.parse(rawArgs) as { model?: string; thinking?: string };
    } catch {
      // Ignore invalid args JSON.
    }
  }

  const job = await loadJob(dbUrl, jobId);
  const prompt = job.prompt?.trim() || '';
  if (!prompt) {
    throw new Error(`docs_chat_job ${jobId} has an empty prompt`);
  }

  const model = args.model?.trim() || job.model?.trim() || process.env.DOCS_CHAT_MODEL?.trim() || 'gemini-4-hydrogen';
  const thinking = args.thinking?.trim() || job.thinking?.trim() || process.env.DOCS_CHAT_THINKING?.trim() || 'medium';

  await saveJob(dbUrl, jobId, {
    ...job,
    status: 'running',
    model,
    thinking,
    updatedAt: new Date().toISOString(),
  });

  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 't12-docschat-'));
  try {
    const schemaPath = path.join(tmpDir, 'schema.json');
    fs.writeFileSync(schemaPath, JSON.stringify(REPLY_SCHEMA), 'utf8');
    const rawText = await runAgy({
      prompt,
      model,
      thinking,
      workDir: tmpDir,
      schemaPath,
    });
    await saveJob(dbUrl, jobId, {
      status: 'done',
      model,
      thinking,
      rawText,
      createdAt: job.createdAt,
      updatedAt: new Date().toISOString(),
    });
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    await saveJob(dbUrl, jobId, {
      status: 'error',
      model,
      thinking,
      error: message,
      createdAt: job.createdAt,
      updatedAt: new Date().toISOString(),
    });
    throw err;
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
}

main().catch((err) => {
  console.error(err instanceof Error ? err.message : String(err));
  process.exit(1);
});
