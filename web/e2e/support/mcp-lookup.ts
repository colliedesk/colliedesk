import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';

// A stand-in for the MCP server a team connects for AI reply drafts to read customer data from: Streamable HTTP
// with plain JSON answers and no session. It refuses server/discover, so the client falls back to initialize.

export interface LookupTool {
  name: string;
  title?: string;
  description: string;
  inputSchema: Record<string, unknown>;
  // readOnly is the server's readOnlyHint; left out, the tool cannot be allowed.
  readOnly?: boolean;
  // answer is the text the tool returns for the arguments it was called with; a promise keeps the call open.
  answer: (args: Record<string, unknown>) => string | Promise<string>;
}

export interface LookupCall { name: string; arguments: Record<string, unknown> }

interface Rpc { jsonrpc: '2.0'; id?: number | string; method: string; params?: Record<string, unknown> }

export async function startLookupServer(tools: LookupTool[], options: { token?: string } = {}) {
  const state = { tools, down: false };
  const calls: LookupCall[] = [];
  const server = createServer((request, response) => {
    let body = '';
    request.on('data', (chunk: Buffer) => { body += chunk.toString(); });
    request.on('end', () => {
      if (state.down) { response.writeHead(503).end(); return; }
      if (options.token && request.headers.authorization !== `Bearer ${options.token}`) { response.writeHead(401).end(); return; }
      if (request.method !== 'POST') { response.writeHead(405).end(); return; }
      const rpc = JSON.parse(body) as Rpc;
      // A notification (notifications/initialized) is taken without an answer.
      if (rpc.id === undefined) { response.writeHead(202).end(); return; }
      const send = (payload: Record<string, unknown>) => {
        response.writeHead(200, { 'Content-Type': 'application/json' });
        response.end(JSON.stringify({ jsonrpc: '2.0', id: rpc.id, ...payload }));
      };
      switch (rpc.method) {
        case 'initialize':
          send({ result: { protocolVersion: String(rpc.params?.protocolVersion ?? '2025-11-25'), capabilities: { tools: {} }, serverInfo: { name: 'stand-in', version: '1.0.0' } } });
          return;
        case 'tools/list':
          send({ result: { tools: state.tools.map(({ name, title, description, inputSchema, readOnly }) => ({
            name, ...(title ? { title } : {}), description, inputSchema, ...(readOnly === undefined ? {} : { annotations: { readOnlyHint: readOnly } }) })) } });
          return;
        case 'tools/call': {
          const name = String(rpc.params?.name ?? '');
          const args = (rpc.params?.arguments ?? {}) as Record<string, unknown>;
          const tool = state.tools.find((item) => item.name === name);
          if (!tool) { send({ error: { code: -32602, message: `unknown tool ${name}` } }); return; }
          calls.push({ name, arguments: args });
          void Promise.resolve(tool.answer(args)).then((text) => send({ result: { content: [{ type: 'text', text }] } }));
          return;
        }
        default:
          send({ error: { code: -32601, message: `method not found: ${rpc.method}` } });
      }
    });
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  return {
    url: `http://127.0.0.1:${(server.address() as AddressInfo).port}/mcp`,
    calls,
    // setDown makes every request fail with 503; setTools changes what the server offers from now on.
    setDown: (down: boolean) => { state.down = down; },
    setTools: (next: LookupTool[]) => { state.tools = next; },
    close: () => { server.closeAllConnections(); server.close(); },
  };
}
