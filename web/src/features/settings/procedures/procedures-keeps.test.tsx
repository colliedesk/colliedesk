import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { PermissionsContext } from '../../../lib/permissions-context';
import { SettingsEditsProvider } from '../settings-edits';
import { ProceduresPanel } from './procedures-panel';
import { at, desk, draftsOn, everything, json, lookupServer, pid, procedure, refused, serverID } from './procedures-fixtures';
import type { Sent } from './procedures-fixtures';

afterEach(() => { vi.unstubAllGlobals(); window.location.hash = ''; });
function mount(value = draftsOn(), permissions = everything) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  client.setQueryData(['me'], { id: 'me', timezone: 'UTC', workspace: { sandbox: false } });
  render(<QueryClientProvider client={client}><PermissionsContext.Provider value={permissions}><SettingsEditsProvider>
    <ProceduresPanel settings={value} timezone="UTC" onOpenProviders={vi.fn()} onOpenFeatures={vi.fn()} onOpenLookups={vi.fn()} /></SettingsEditsProvider></PermissionsContext.Provider></QueryClientProvider>);
  return client;
}
const press = (name: string | RegExp) => fireEvent.click(screen.getByRole('button', { name }));
const type = (label: string | RegExp, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const tool = { server_id: serverID, server_label: 'Orders', tool: 'get_order', title: 'Get order', available: true, unavailable_reason: null };

test('keeps the typed text when someone else moves the procedure to the trash', async () => {
  const api = desk({ items: [procedure()] });
  const client = mount();
  fireEvent.click(await screen.findByRole('button', { name: 'Open Refund request' }));
  type('Steps', 'Forty minutes of writing.');
  api.state.items = [];
  await act(async () => { await client.refetchQueries({ queryKey: ['ai-procedures'] }); });
  await act(async () => { await new Promise((r) => setTimeout(r, 50)); });
  expect(screen.getByDisplayValue('Forty minutes of writing.')).toBeInTheDocument();
});
test('keeps what is typed while Save is in flight', async () => {
  let go = () => {};
  const held = new Promise<void>((done) => { go = done; });
  desk({ items: [procedure()], answer: async (s: Sent) => { if (s.method === 'PATCH') await held; return undefined; } });
  mount();
  fireEvent.click(await screen.findByRole('button', { name: 'Open Refund request' }));
  type('Steps', 'one'); press('Save');
  type('Steps', 'one two three');
  await act(async () => { go(); });
  await waitFor(() => expect(screen.getAllByRole('status').map((n) => n.textContent).join()).toContain('Saved'));
  expect((screen.getByLabelText('Steps') as HTMLTextAreaElement).value).toBe('one two three');
});
test('does not call a tool turned off before Lookups is read', async () => {
  desk({ items: [procedure({ tools: [tool] })], answer: (s) => (s.path === '/api/v1/ai/lookup-servers' ? json({ error: { code: 'x', message: 'x' } }, 500) : undefined) });
  mount();
  fireEvent.click(await screen.findByRole('button', { name: 'Open Refund request' }));
  await act(async () => { await new Promise((r) => setTimeout(r, 30)); });
  expect(screen.queryByText('Turned off in Lookups, so AI cannot use it.')).toBeNull();
});
test('says what changes for lookups when Lookups could not be read', async () => {
  desk({ items: [procedure()], answer: (s) => (s.path === '/api/v1/ai/lookup-servers' ? json({ error: { code: 'x', message: 'x' } }, 500) : undefined) });
  mount();
  fireEvent.click(await screen.findByRole('button', { name: 'Make Refund request live' }));
  const dialog = screen.getByRole('alertdialog');
  expect(within(dialog).queryByText(/Lookups change/) ?? (within(dialog).getByRole('button', { name: 'Make live' }) as HTMLButtonElement).disabled).toBeTruthy();
});
test('gives a reader no Restore in the history', async () => {
  const v = (n: number) => ({ version: n, kind: 'edit', restored_from_version: null, changed_by: null, token: null, created_at: at, name: 'Refund request', use_when: 'x', steps: 'y' + n, hand_off_when: '', tools: [] });
  desk({ items: [procedure({ version: 2 })], answer: (s) => (s.path.includes('/versions') ? json({ items: [v(2), v(1)], next_before_version: null }) : undefined) });
  window.location.hash = `#procedure-${pid(1)}`;
  mount(draftsOn(), ['ai_assist:read', 'ai_settings:read']);
  fireEvent.click(await screen.findByRole('button', { name: 'History' }));
  await screen.findByText(/y1/);
  expect(screen.queryByRole('button', { name: /Restore/ })).toBeNull();
});
test('makes it live on the second try after someone else changed it', async () => {
  const api = desk({ items: [procedure()], answer: (s) => {
    if (s.method !== 'PATCH') return undefined;
    return (s.body as { updated_at: string }).updated_at === api.state.items[0]!.updated_at ? undefined : refused('changed_elsewhere', 'changed');
  } });
  mount();
  await screen.findByRole('button', { name: 'Make Refund request live' });
  api.state.items = [procedure({ version: 2, steps: 'theirs', updated_at: '2026-12-24T11:00:00Z' })];
  press('Make Refund request live');
  fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Make live' }));
  await screen.findByText('changed');
  fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Cancel' }));
  await act(async () => { await new Promise((r) => setTimeout(r, 30)); });
  press('Make Refund request live');
  fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Make live' }));
  await waitFor(() => expect(api.state.items[0]!.live_version).toBe(2));
});
test('says what Auto does when only one channel is on Auto', async () => {
  desk({ items: [procedure()] });
  mount({ ...draftsOn('suggest'), channels: [{ channel_id: pid(5), channel_name: 'Support', scope: '', slot: 'draft', level: 'auto', effective_level: 'auto', off_reason: null, options: null, updated_by: null, updated_at: at }] });
  fireEvent.click(await screen.findByRole('button', { name: 'Make Refund request live' }));
  expect(within(screen.getByRole('alertdialog')).getByText(/AI can still send replies by itself/)).toBeInTheDocument();
});
test('never makes a teammate’s newer version live from Undo', async () => {
  // The server refuses a change that was read before the newest save.
  const api = desk({ items: [procedure({ version: 3, live_version: 3 })], answer: (s) => (s.method === 'PATCH' && (s.body as { updated_at: string }).updated_at !== api.state.items[0]!.updated_at
    ? refused('changed_elsewhere', 'Someone else changed it.') : undefined) });
  const client = mount();
  fireEvent.click(await screen.findByRole('button', { name: /Actions for Refund request/ }));
  fireEvent.click(screen.getByRole('menuitem', { name: 'Turn off' }));
  await screen.findByText('Turned off.');
  api.state.items = [{ ...api.state.items[0]!, version: 4, updated_at: '2026-12-25T11:00:00Z' }];
  await act(async () => { await client.refetchQueries({ queryKey: ['ai-procedures'] }); });
  press('Undo');
  await act(async () => { await new Promise((r) => setTimeout(r, 30)); });
  expect(api.state.items[0]!.live_version).not.toBe(4);
  expect(screen.getByText('Someone else changed it.')).toBeInTheDocument();
});
test('takes "Make version 4 live" away once more is typed', async () => {
  const api = desk({ items: [procedure({ version: 3, live_version: 3 })] });
  mount();
  fireEvent.click(await screen.findByRole('button', { name: 'Open Refund request' }));
  type('Steps', 'four'); press('Save');
  await screen.findByRole('button', { name: 'Make version 4 live' });
  type('Steps', 'half a sent');
  expect(screen.queryByRole('button', { name: 'Make version 4 live' })).toBeNull();
  expect(api.state.items[0]!.live_version).toBe(3);
});
