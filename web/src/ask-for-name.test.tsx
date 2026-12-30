import { QueryClientProvider } from '@tanstack/react-query';
import { RouterProvider, createMemoryHistory, createRouter } from '@tanstack/react-router';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { routeTree } from './app';
import { giveFirstName } from './features/auth/test-signup-answers';
import { createQueryClient } from './query-client';
import { permissionsOf, rolesOf } from './test-roles';

// A person who joined before names were asked for, or by an address that gives none, is asked for theirs once after
// signing in. The server says who (ask_name) and remembers the answer.
const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status });
const me = (over: object = {}) => ({
  agent: { id: '11111111-1111-4111-8111-111111111111', email: 'tu@northwind.example', first_name: '', last_name: '', display_name: '', roles: rolesOf('agent'), timezone_override: null, public_name: null },
  workspace: { id: '22222222-2222-4222-8222-222222222222', slug: 'northwind', name: 'Northwind', timezone: 'UTC' },
  timezone: 'UTC', token: null, permissions: permissionsOf('agent'), plan: null, ask_name: true, ...over,
});
const config = { cloud_sign_in: { enabled: false, publishable_key: null }, billing: { enabled: false }, signup: { enabled: false }, limits: { outgoing_attachments_bytes: 1, outgoing_attachments_files: 1 },
  product_analytics: { enabled: false, key: null, host: null, realm: null }, ai: { server_provider: false } };
let current: ReturnType<typeof me>;
let refuse: boolean;
const sent: unknown[] = [];
beforeEach(() => {
  current = me();
  refuse = false;
  sent.length = 0;
  vi.stubGlobal('fetch', vi.fn((url: string, init?: RequestInit) => {
    const path = String(url).split('?')[0];
    if (path === '/api/v1/auth/me') return Promise.resolve(json(200, current));
    if (path === '/api/v1/config') return Promise.resolve(json(200, config));
    if (path === '/api/v1/agents/me/display-name') {
      if (refuse) return Promise.resolve(json(500, { error: { code: 'internal_error', message: 'no' } }));
      const body = JSON.parse(String(init?.body)) as { first_name?: string; last_name?: string };
      sent.push(body);
      const agent = body.first_name ? { ...current.agent, ...body, display_name: `${body.first_name} ${body.last_name ?? ''}`.trim() } : current.agent;
      current = me({ ask_name: false, agent });
      return Promise.resolve(json(200, agent));
    }
    // The rest of the app stays on its way: the question must not wait for it.
    return new Promise<Response>(() => {});
  }));
});
afterEach(cleanup);

function open(path: string) {
  const router = createRouter({ routeTree, history: createMemoryHistory({ initialEntries: [path] }), context: {} });
  render(<QueryClientProvider client={createQueryClient()}><RouterProvider router={router} /></QueryClientProvider>);
  return router;
}
const question = () => screen.findByRole('heading', { level: 1, name: 'What is your name?' });
const app = () => screen.findByRole('region', { name: 'Signed in as' });

test('a person without a name is asked for it, and Save and continue opens the page they were going to', async () => {
  const router = open('/settings/account');
  await question();
  expect(screen.getByText('Your team sees tu@northwind.example until you add one.')).toBeInTheDocument();
  expect(screen.queryByRole('navigation', { name: 'Settings sections' })).not.toBeInTheDocument();
  expect(screen.getByRole('textbox', { name: 'First name' })).toHaveFocus();
  fireEvent.click(screen.getByRole('button', { name: 'Save and continue' }));
  expect(sent).toEqual([]);
  expect(screen.getByRole('textbox', { name: 'First name' })).toHaveAccessibleDescription('Enter your first name.');
  giveFirstName(' Tú ');
  fireEvent.change(screen.getByRole('textbox', { name: 'Last name' }), { target: { value: 'Hoàng' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save and continue' }));
  expect(await screen.findByRole('link', { name: 'Back to app' })).toBeInTheDocument();
  expect(sent).toEqual([{ first_name: 'Tú', last_name: 'Hoàng' }]);
  expect(router.state.location.pathname).toBe('/settings/account');
  expect(screen.queryByRole('heading', { level: 1, name: 'What is your name?' })).not.toBeInTheDocument();
});

test('Not now opens the app and tells the server, so no device asks again', async () => {
  open('/');
  await question();
  fireEvent.click(screen.getByRole('button', { name: 'Not now' }));
  await app();
  expect(sent).toEqual([{ ask_name: false }]);
});

test('an answer that did not reach the server says so and keeps what was typed', async () => {
  refuse = true;
  open('/');
  await question();
  giveFirstName('Tú');
  fireEvent.click(screen.getByRole('button', { name: 'Save and continue' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Your name was not saved. Try again.');
  expect(screen.getByRole('textbox', { name: 'First name' })).toHaveValue('Tú');
  refuse = false;
  fireEvent.click(screen.getByRole('button', { name: 'Save and continue' }));
  await app();
});

test('everyone else, and a person whose workspace is locked, goes straight to the app', async () => {
  current = me({ ask_name: false });
  open('/');
  await app();
  expect(screen.queryByRole('heading', { level: 1, name: 'What is your name?' })).not.toBeInTheDocument();
  cleanup();
  current = me({ plan: { plan: 'trial', trial_ends_at: '2026-10-01T00:00:00Z', locked: true, trial_extended: false, agents_over: 0, seat_paused: false, internal: false } });
  open('/');
  await waitFor(() => expect(document.querySelector('.locked-screen')).toBeInTheDocument());
  expect(screen.queryByRole('heading', { level: 1, name: 'What is your name?' })).not.toBeInTheDocument();
});
