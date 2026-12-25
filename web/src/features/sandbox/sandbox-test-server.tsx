import { QueryClientProvider } from '@tanstack/react-query';
import { RouterProvider, createMemoryHistory, createRouter } from '@tanstack/react-router';
import { configure, render } from '@testing-library/react';
import { vi } from 'vitest';
import { routeTree } from '../../app';
import { createQueryClient } from '../../query-client';
import { permissionsOf, rolesOf } from '../../test-roles';

// A workspace and its sandbox as the server answers them, behind the whole app. The first screen of a file also
// loads its chunks, which takes more than the default second on a busy machine.
configure({ asyncUtilTimeout: 5000 });
export const fetchMock = vi.fn();

export const parent = { name: 'Beta Desk', url: 'https://beta-desk.example.com/' };
export const sandbox = { slug: 'beta-desk-sandbox', name: 'Beta Desk sandbox', url: 'https://beta-desk-sandbox.example.com/',
  created_at: '2026-11-13T00:00:00Z', seeded_at: '2026-11-13T00:00:00Z', conversations: 12 };

export interface Server {
  // The session is in the sandbox itself.
  inside?: boolean;
  role?: 'admin' | 'agent';
  status?: { sandbox?: typeof sandbox | null; parent?: typeof parent | null; can_return?: boolean };
  openRefused?: 'no_way_back' | 'internal';
  resetFails?: boolean;
  hostedAI?: boolean;
  tokens?: boolean;
  // The one token there is was revoked.
  revoked?: boolean;
  // The sandbox was deleted elsewhere: it is gone from the first Open or Reset on.
  gone?: boolean;
  analytics?: boolean;
  // Milliseconds before the server says who is signed in.
  meDelay?: number;
}

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status });

export function serve(options: Server = {}) {
  const role = options.role ?? 'admin';
  const inside = options.inside ?? false;
  const me = {
    agent: { id: '11111111-1111-4111-8111-111111111111', email: 'sam@example.com', display_name: 'Sam', roles: rolesOf(role), timezone_override: null, public_name: null },
    workspace: { id: '22222222-2222-4222-8222-222222222222', slug: inside ? sandbox.slug : 'beta-desk', name: inside ? sandbox.name : 'Beta Desk', timezone: 'UTC', sandbox: inside },
    timezone: 'UTC', token: null, permissions: permissionsOf(role), plan: null,
  };
  const status = {
    sandbox, in_sandbox: inside, parent: inside ? parent : null, can_return: inside,
    ...options.status,
  };
  const session = { id: '44444444-4444-4444-8444-444444444444', agent_id: me.agent.id, agent_email: me.agent.email, agent_name: 'Sam', label: 'Browser', current: true,
    token: options.tokens || options.revoked ? { kind: 'custom', role: null, role_held: false, permissions: [], legacy_tier: null } : null, role: null, permissions: [],
    created_at: '2026-11-13T00:00:00Z', last_seen_at: '2026-11-13T00:00:00Z', expires_at: '2099-01-01T00:00:00Z', revoked_at: options.revoked ? '2026-11-14T00:00:00Z' : null };
  let current: typeof status = status;
  // Another tab changed the session: from then on the server answers for another workspace.
  let switched = false;
  fetchMock.mockImplementation((url: string, init?: RequestInit) => {
    const path = url.split('?')[0];
    const method = init?.method ?? 'GET';
    if (path === '/api/v1/config') {
      return Promise.resolve(json(200, { app_origin: window.location.origin, workspace_hosts: false, cloud_sign_in: { enabled: false, publishable_key: null },
        billing: { enabled: options.hostedAI ?? false }, signup: { enabled: false }, limits: { outgoing_attachments_bytes: 10485760, outgoing_attachments_files: 10 },
        product_analytics: options.analytics ? { enabled: true, key: 'phc_test', host: 'https://ph.example.com', realm: 'cloud' } : { enabled: false, key: null, host: null, realm: null },
        ai: { server_provider: false } }));
    }
    // The server refuses a request that names another workspace than the session's.
    const named = (init?.headers as Record<string, string> | undefined)?.['X-Workspace-Id'];
    if (switched && named && named !== '33333333-3333-4333-8333-333333333333') {
      return Promise.resolve(json(409, { error: { code: 'workspace_changed', message: 'This session is another workspace now.' } }));
    }
    if (path === '/api/v1/auth/me') {
      const body = switched ? { ...me, workspace: { ...me.workspace, id: '33333333-3333-4333-8333-333333333333', sandbox: false } } : me;
      return new Promise((done) => setTimeout(() => done(json(200, body)), options.meDelay ?? 0));
    }
    if (path === '/api/v1/auth/logout') return Promise.resolve(new Response(null, { status: 204 }));
    if (options.gone && (path === '/api/v1/sandbox/open' || path === '/api/v1/sandbox/reset')) {
      current = { ...current, sandbox: null as never };
      return Promise.resolve(json(404, { error: { code: 'not_found', message: 'Not found.' } }));
    }
    if (path === '/api/v1/auth/sessions') return Promise.resolve(json(200, { items: [session] }));
    if (path === '/api/v1/sandbox' && method === 'GET') return Promise.resolve(json(200, current));
    if (path === '/api/v1/sandbox' && method === 'PUT') { current = { ...current, sandbox }; return Promise.resolve(json(200, current)); }
    if (path === '/api/v1/sandbox' && method === 'DELETE') { current = { ...current, sandbox: null as never }; return Promise.resolve(new Response(null, { status: 204 })); }
    if (path === '/api/v1/sandbox/reset') {
      if (options.resetFails) return Promise.resolve(json(500, { error: { code: 'internal', message: 'Something went wrong.' } }));
      // A reset leaves the samples whole again.
      current = { ...current, sandbox: current.sandbox && { ...current.sandbox, seeded_at: sandbox.seeded_at } };
      return Promise.resolve(json(200, current));
    }
    if (path === '/api/v1/sandbox/open') {
      if (options.openRefused === 'no_way_back') return Promise.resolve(json(409, { error: { code: 'no_way_back', message: 'This browser is no longer signed in there.' } }));
      if (options.openRefused) return Promise.resolve(json(500, { error: { code: 'internal', message: 'Something went wrong.' } }));
      return Promise.resolve(json(200, { url: inside ? parent.url : sandbox.url, expires_at: null, opens: inside ? 'workspace' : 'sandbox' }));
    }
    if (path === '/api/v1/inbox/activity') return Promise.resolve(json(200, { now: '2026-11-13T10:00:00Z', new_conversations: [], assigned_to_me: [], updated: [] }));
    return Promise.resolve(json(200, { items: [], page: 1, page_size: 50 }));
  });
  return { switchWorkspace: () => { switched = true; } };
}

export const calls = (path: string, method = 'GET') => fetchMock.mock.calls.filter(([url, init]) => String(url).split('?')[0] === path && ((init as RequestInit | undefined)?.method ?? 'GET') === method);

export function openApp(path: string) {
  const router = createRouter({ routeTree, history: createMemoryHistory({ initialEntries: [path] }) });
  render(<QueryClientProvider client={createQueryClient()}><RouterProvider router={router} /></QueryClientProvider>);
  return router;
}
