import { spawn, spawnSync } from 'node:child_process';
import type { ChildProcess } from 'node:child_process';
import { mkdirSync } from 'node:fs';
import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { join } from 'node:path';
import { scratchDir } from './checkout';
import { goEnv } from './cli';

// startStandIn builds server/cmd/<name> and runs it with args, resolving once GET <ready> answers.
export async function startStandIn(name: string, args: string[], ready: string): Promise<ChildProcess> {
  const bin = join(scratchDir, 'bin', name);
  mkdirSync(join(scratchDir, 'bin'), { recursive: true });
  const built = spawnSync('go', ['build', '-o', bin, `./cmd/${name}`], { cwd: '../server', encoding: 'utf8', env: { ...process.env, ...goEnv } });
  if (built.status !== 0) throw new Error(`go build ${name} failed: ${built.stderr}`);
  const child = spawn(bin, args, { stdio: ['ignore', 'inherit', 'inherit'] });
  const deadline = Date.now() + 30_000;
  while (Date.now() < deadline) {
    if (child.exitCode !== null) throw new Error(`${name} exited with ${child.exitCode}`);
    try {
      if ((await fetch(ready)).ok) return child;
    } catch { /* not listening yet */ }
    await new Promise((resolve) => setTimeout(resolve, 200));
  }
  child.kill('SIGTERM');
  throw new Error(`${name} did not start`);
}

// What a draft's model is asked with (the OpenAI-compatible API).
export interface ToolModelRequest {
  messages: Array<{ role: string; content: string | null; tool_call_id?: string; tool_calls?: unknown[] }>;
  tools?: Array<{ type: 'function'; function: { name: string; description?: string; parameters: { properties?: Record<string, unknown> } } }>;
  tool_choice?: unknown;
  response_format?: { json_schema?: { schema?: { properties?: Record<string, unknown> } } };
}

// What a call that is no draft asks for, told by its answer's schema: which procedure fits (the first one), how
// close a draft of a backtest came (close), the kinds of request in the history (one, of the first five) or how the
// team handles a kind (a procedure with an address to check).
const otherAnswer = (asked: Record<string, unknown>) => ('procedure' in asked ? { procedure: 'p1' }
  : 'score' in asked ? { score: 'close', cause: 'other', reason: 'Same answer.' }
    : 'kinds' in asked ? { kinds: [{ name: 'Money back', conversations: ['c1', 'c2', 'c3', 'c4', 'c5'] }] }
      : 'use_when' in asked ? { name: 'Money back', use_when: 'The customer asks about money back.', steps: '1. Say it is refunded.\n2. Write to refunds@pay-desk.example if it is not.', hand_off_when: '' }
        : undefined);

// startToolModel stands in for a model that reads data while it drafts. Asked with tools and nothing read yet,
// it calls the tools that calls names (by the end of their name: the server's label comes first), once. Its
// reply then quotes every result it was given, so a test sees that the lookup reached the draft.
export async function startToolModel(calls: (request: ToolModelRequest) => Array<{ tool: string; arguments?: Record<string, unknown> }>) {
  const requests: ToolModelRequest[] = [];
  const server = createServer((request, response) => {
    let body = '';
    request.on('data', (chunk: Buffer) => { body += chunk.toString(); });
    request.on('end', () => {
      const chat = JSON.parse(body || '{}') as ToolModelRequest;
      requests.push(chat);
      const results = (chat.messages ?? []).filter((message) => message.role === 'tool').map((message) => message.content ?? '');
      const wanted = chat.tools && chat.tool_choice !== 'none' && results.length === 0
        ? calls(chat).flatMap((call, index) => {
          const name = chat.tools?.find((tool) => tool.function.name.endsWith(call.tool))?.function.name;
          return name ? [{ id: `call_${index + 1}`, type: 'function', function: { name, arguments: JSON.stringify(call.arguments ?? {}) } }] : [];
        })
        : [];
      const message = wanted.length > 0
        ? { role: 'assistant', content: null, tool_calls: wanted }
        : { role: 'assistant', content: JSON.stringify(otherAnswer(chat.response_format?.json_schema?.schema?.properties ?? {}) ?? { reply_text: results.length > 0 ? `Here is what we have: ${results.join(' ')}` : 'Thanks, we are looking into it.', source_ids: [], missing_info: '' }) };
      response.setHeader('Content-Type', 'application/json');
      response.end(JSON.stringify({ id: 'fake', model: 'llama-4-scout', choices: [{ message, finish_reason: wanted.length > 0 ? 'tool_calls' : 'stop' }], usage: { prompt_tokens: 900, completion_tokens: 40 } }));
    });
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  return { url: `http://127.0.0.1:${(server.address() as AddressInfo).port}/v1`, requests, close: () => { server.closeAllConnections(); server.close(); } };
}
