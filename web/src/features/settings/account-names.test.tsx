import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, expect, test, vi } from 'vitest';
import { permissionsOf, rolesOf } from '../../test-roles';
import { AccountRoute } from './account-route';

// Account → Profile: first, last and display name (Paper "20 Settings", S0-g). The server's rule is played here: an
// empty display name starts as first plus last name, one that is set stays.
const names = { first_name: 'Tú', last_name: 'Hoàng', display_name: 'Hoàng Tú' };
let agent: Record<string, unknown>;
const sent: Record<string, unknown>[] = [];
const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200 });
beforeEach(() => {
  agent = { id: '11111111-1111-4111-8111-111111111111', email: 'tu@northwind.example', ...names, roles: rolesOf('agent'), timezone_override: null, public_name: null };
  sent.length = 0;
  vi.stubGlobal('fetch', vi.fn((url: string, init?: RequestInit) => {
    const path = String(url).split('?')[0];
    if (path === '/api/v1/auth/me') return Promise.resolve(json({ agent, workspace: { id: '22222222-2222-4222-8222-222222222222', slug: 'northwind', name: 'Northwind', timezone: 'UTC' }, timezone: 'UTC', token: null, permissions: permissionsOf('agent'), plan: null }));
    if (path === '/api/v1/auth/sessions') return Promise.resolve(json({ items: [] }));
    if (path === '/api/v1/agents/me/display-name') {
      const body = JSON.parse(String(init?.body)) as Record<string, string>;
      sent.push(body);
      const next = { ...agent, ...body } as Record<string, string>;
      if (next.display_name === '' && next.first_name) next.display_name = `${next.first_name} ${next.last_name}`.trim();
      agent = next;
      return Promise.resolve(json(agent));
    }
    return new Promise<Response>(() => {});
  }));
});

const field = (name: string) => screen.getByRole('textbox', { name });
const type = (name: string, value: string) => fireEvent.change(field(name), { target: { value } });
const bar = () => screen.queryByRole('region', { name: 'Unsaved changes' });
const save = () => fireEvent.click(within(bar()!).getByRole('button', { name: /^Save/ }));
async function show(over: Partial<typeof names> = {}) {
  agent = { ...agent, ...over };
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><AccountRoute /></QueryClientProvider>);
  await screen.findByRole('textbox', { name: 'First name' });
}

test('Profile shows first, last and display name, each saying who sees it', async () => {
  await show();
  expect([field('First name'), field('Last name'), field('Display name')].map((box) => (box as HTMLInputElement).value)).toEqual(['Tú', 'Hoàng', 'Hoàng Tú']);
  expect(field('First name')).toHaveAccessibleDescription('Your team sees this in lists');
  expect(field('Last name')).toHaveAccessibleDescription('Optional');
  expect(field('Display name')).toHaveAccessibleDescription('Your full name, as customers see it');
});

test('the names changed are saved together in one request, and a display name that was not changed is not sent', async () => {
  await show();
  type('First name', ' Tu ');
  type('Last name', '');
  expect(bar()).toHaveTextContent('First name, Last name');
  save();
  await waitFor(() => expect(sent).toEqual([{ first_name: 'Tu', last_name: '' }]));
  await waitFor(() => expect(bar()).not.toBeInTheDocument());
  expect(field('Display name')).toHaveValue('Hoàng Tú');
});

test('an empty display name shows what it will start as, and a cleared one goes back to first plus last name', async () => {
  await show({ first_name: '', last_name: '', display_name: '' });
  expect(field('Display name')).toHaveAttribute('placeholder', 'tu@northwind.example');
  type('First name', 'Tú');
  type('Last name', 'Hoàng');
  expect(field('Display name')).toHaveAttribute('placeholder', 'Tú Hoàng');
  save();
  await waitFor(() => expect(field('Display name')).toHaveValue('Tú Hoàng'));
  // Clearing it asks the server for the same text it had: the field shows it again, and nothing is left to save.
  type('Display name', '');
  save();
  await waitFor(() => expect(sent.at(-1)).toEqual({ display_name: '' }));
  await waitFor(() => expect(field('Display name')).toHaveValue('Tú Hoàng'));
  expect(bar()).not.toBeInTheDocument();
});

test('Discard puts all three names back', async () => {
  await show();
  type('First name', 'X');
  type('Display name', 'Y');
  fireEvent.click(within(bar()!).getByRole('button', { name: 'Discard' }));
  expect(field('First name')).toHaveValue('Tú');
  expect(field('Display name')).toHaveValue('Hoàng Tú');
});
