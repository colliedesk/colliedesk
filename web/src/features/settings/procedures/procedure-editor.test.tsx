import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { at, desk, lookupServer, lookupTool, pid, procedure, refused, renderPanel, serverID } from './procedures-fixtures';

afterEach(() => { vi.unstubAllGlobals(); window.location.hash = ''; });

const press = (name: string | RegExp) => fireEvent.click(screen.getByRole('button', { name }));
const type = (label: string | RegExp, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const openNew = async () => { fireEvent.click(await screen.findByRole('button', { name: 'New procedure' })); };
const openRow = async (name: string) => { fireEvent.click(await screen.findByRole('button', { name: `Open ${name}` })); };
const fill = () => { type('Name', 'Refunds'); type('Use when', 'They want money back.'); type('Steps', '1. Look it up.'); };
const writes = (api: ReturnType<typeof desk>) => api.sent.filter((s) => s.method !== 'GET').map((s) => [s.method, s.path, s.body]);
const statusText = () => screen.getAllByRole('status').map((node) => node.textContent).join(' ');

test('the errors are said under their fields and the first is focused', async () => {
  const api = desk();
  renderPanel();
  await openNew();
  expect(screen.getByRole('heading', { name: 'New procedure' })).toHaveFocus();
  press('Save');
  expect(screen.getByText('A procedure needs a name.')).toBeInTheDocument();
  expect(screen.getByText('Say which requests it is for.')).toBeInTheDocument();
  expect(screen.getByText('Write at least one step.')).toBeInTheDocument();
  expect(screen.getByLabelText('Name')).toHaveFocus();
  expect(api.sent).toEqual([]);
});

test('a name in use is said under Name', async () => {
  desk({ answer: (s) => (s.method === 'POST' ? refused('procedure_name_taken', 'taken') : undefined) });
  renderPanel();
  await openNew();
  fill();
  press('Save');
  expect(await screen.findByText('Another procedure has this name. Pick a different one.')).toBeInTheDocument();
  expect(screen.getByLabelText('Name')).toHaveAttribute('aria-invalid', 'true');
});

test('a new procedure saves once and is not live', async () => {
  const api = desk();
  renderPanel();
  await openNew();
  fill();
  press('Save');
  await waitFor(() => expect(statusText()).toContain('Saved. It is not live yet.'));
  expect(api.sent[0]).toMatchObject({ method: 'POST', body: { name: 'Refunds', use_when: 'They want money back.', steps: '1. Look it up.', hand_off_when: '', tools: [] } });
  expect(api.sent[0]!.key).toBeTruthy();
  expect(screen.getByRole('heading', { name: 'Refunds' })).toBeInTheDocument();
  // Nothing typed since: it can only be made live.
  expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Make live' })).toBeEnabled();
});

test('a live procedure saved keeps AI on the old version until made live', async () => {
  const live = procedure({ version: 3, live_version: 3 });
  const api = desk({ items: [live] });
  renderPanel();
  await openRow('Refund request');
  expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Save and make live' })).toBeDisabled();
  type('Steps', 'New steps.');
  press('Save');
  await waitFor(() => expect(statusText()).toContain('Saved as version 4. AI still follows version 3.'));
  expect(writes(api)).toEqual([['PATCH', `/api/v1/ai/procedures/${live.id}`, { updated_at: at, steps: 'New steps.' }]]);
  expect(screen.getByText('You are editing version 4. AI follows version 3 until you make this one live.')).toBeInTheDocument();
  press('Make version 4 live');
  expect(screen.getByRole('alertdialog', { name: 'Make version 4 of “Refund request” live?' })).toBeInTheDocument();
});

test('save and make live on an existing procedure is one call, then the list says so', async () => {
  const live = procedure({ version: 3, live_version: 3 });
  const api = desk({ items: [live] });
  renderPanel();
  await openRow('Refund request');
  type('Steps', 'New steps.');
  press('Save and make live');
  const dialog = screen.getByRole('alertdialog');
  expect(api.sent).toEqual([]);
  fireEvent.click(within(dialog).getByRole('button', { name: 'Make live' }));
  expect(await screen.findByText('Live now, version 4.')).toBeInTheDocument();
  expect(writes(api)).toEqual([['PATCH', `/api/v1/ai/procedures/${live.id}`, { updated_at: at, steps: 'New steps.', live: true }]]);
  // The result under the row is focused: it is what just happened.
  await waitFor(() => expect(screen.getByText('Live now, version 4.').closest('span[tabindex]')).toHaveFocus());
});

test('cancel in the dialog saves nothing', async () => {
  const api = desk();
  renderPanel();
  await openNew();
  fill();
  press('Save and make live');
  fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Cancel' }));
  expect(api.sent).toEqual([]);
});

test('a new procedure that cannot go live is kept, and pressing again does not create a second one', async () => {
  let refuse = true;
  const api = desk({ answer: (s) => (s.method === 'PATCH' && refuse ? refused('procedure_live_limit', '20 procedures can be live at once. Turn one off first. Nothing changed.') : undefined) });
  renderPanel();
  await openNew();
  fill();
  press('Save and make live');
  fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Make live' }));
  expect(await screen.findByText('Saved. It is not live yet. 20 procedures can be live at once. Turn one off first. Nothing changed.')).toBeInTheDocument();
  refuse = false;
  press('Make live');
  fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Make live' }));
  await screen.findByText('Live now, version 1.');
  expect(api.sent.filter((s) => s.method === 'POST')).toHaveLength(1);
});

test('someone else saving first keeps the text and offers to reload', async () => {
  const api = desk({ items: [procedure()], answer: (s) => (s.method === 'PATCH' ? refused('changed_elsewhere', 'x') : undefined) });
  renderPanel();
  await openRow('Refund request');
  type('Steps', 'Mine.');
  press('Save');
  expect(await screen.findByRole('alert')).toHaveTextContent('Someone else changed this procedure. Copy what you need, then reload to see theirs.');
  expect(screen.getByLabelText('Steps')).toHaveValue('Mine.');
  api.state.items = [procedure({ steps: 'Theirs.', version: 2, updated_at: '2026-12-24T11:00:00Z' })];
  press('Reload');
  await waitFor(() => expect(screen.getByLabelText('Steps')).toHaveValue('Theirs.'));
});

test('leaving unsaved text asks first', async () => {
  desk();
  const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false);
  renderPanel();
  await openNew();
  type('Name', 'x');
  press('Cancel');
  expect(confirm).toHaveBeenCalled();
  expect(screen.getByLabelText('Name')).toHaveValue('x');
  confirm.mockReturnValue(true);
  press('Cancel');
  expect(await screen.findByRole('button', { name: 'New procedure' })).toBeInTheDocument();
  confirm.mockRestore();
});

test('only allowed tools are offered; a ticked one turned off can still be unticked', async () => {
  const servers = [lookupServer([lookupTool(), lookupTool({ name: 'search_returns', title: 'Search returns', customer_argument: null }), lookupTool({ name: 'hidden', title: 'Hidden', allowed: false })])];
  const gone = { server_id: serverID, server_label: 'Orders', tool: 'old', title: 'Old lookup', available: false, unavailable_reason: 'tool_off' as const };
  desk({ items: [procedure({ tools: [gone] })], servers });
  renderPanel();
  await openRow('Refund request');
  const tools = await screen.findByRole('group', { name: /What AI may look up/ });
  await within(tools).findByLabelText(/Get order/);
  expect(within(tools).getByText('Orders · limited to this customer')).toBeInTheDocument();
  expect(within(tools).getByText('Orders · not limited to this customer')).toBeInTheDocument();
  expect(within(tools).queryByText('Hidden')).toBeNull();
  const old = within(tools).getByLabelText(/Old lookup/);
  expect(old).toBeChecked();
  expect(within(tools).getByText('Turned off in Lookups, so AI cannot use it.')).toBeInTheDocument();
  fireEvent.click(old);
  expect(within(tools).queryByLabelText(/Old lookup/)).toBeNull();
});

test('ten tools are the most', async () => {
  const many = Array.from({ length: 11 }, (_, i) => lookupTool({ name: `t${i}`, title: `Tool ${i}` }));
  desk({ servers: [lookupServer(many)] });
  renderPanel();
  await openNew();
  const tools = screen.getByRole('group', { name: /What AI may look up/ });
  await within(tools).findByLabelText(/Tool 0/);
  for (let i = 0; i < 10; i++) fireEvent.click(within(tools).getByLabelText(new RegExp(`Tool ${i}Orders`)));
  expect(within(tools).getByText('10 of 10. Untick one to tick another.')).toBeInTheDocument();
  expect(within(tools).getByLabelText(/Tool 10Orders/)).toBeDisabled();
});

test('with nothing set up in Lookups it says so and opens Lookups', async () => {
  desk();
  const view = renderPanel();
  await openNew();
  expect(await screen.findByText('Nothing is set up in Lookups yet.', { exact: false })).toBeInTheDocument();
  press('Open Lookups');
  expect(view.onOpenLookups).toHaveBeenCalled();
});

test('the characters left show only near the limit', async () => {
  desk();
  renderPanel();
  await openNew();
  type('Name', 'x'.repeat(50));
  expect(screen.queryByText(/characters left/)).toBeNull();
  type('Name', 'x'.repeat(75));
  expect(screen.getByText('5 characters left')).toBeInTheDocument();
});

test('history is named for the procedure, focused, restores a version and returns focus', async () => {
  const item = procedure({ version: 4, live_version: 4, steps: 'Now.' });
  const version = (n: number, steps: string) => ({ version: n, kind: 'edit', restored_from_version: null, changed_by: { agent_id: pid(5), name: 'Ana' }, token: null, created_at: at,
    name: item.name, use_when: item.use_when, steps, hand_off_when: '', tools: [] });
  const api = desk({ items: [item], answer: (s) => (s.path.includes('/versions') && s.method === 'GET'
    ? new Response(JSON.stringify({ items: [version(4, 'Now.'), version(3, 'Then.')], next_before_version: null }), { headers: { 'Content-Type': 'application/json' } }) : undefined) });
  renderPanel();
  await openRow('Refund request');
  press('History');
  const history = await screen.findByRole('region', { name: 'History of Refund request' });
  expect(within(history).getByText('History of Refund request')).toHaveFocus();
  expect(await within(history).findByText('Steps changed')).toBeInTheDocument();
  expect(within(history).getByText('Live')).toBeInTheDocument();
  fireEvent.click(within(history).getByRole('button', { name: 'Restore version 3' }));
  await waitFor(() => expect(statusText()).toContain('Version 3 is back as version 5. It is not live yet.'));
  expect(api.sent[0]!.key).toBeTruthy();
  expect(screen.getByRole('button', { name: 'Make version 5 live' })).toBeInTheDocument();
  fireEvent.click(within(history).getByRole('button', { name: 'Close history' }));
  expect(screen.getByRole('button', { name: 'History' })).toHaveFocus();
});

test('a reader sees the four fields as text and only History', async () => {
  desk({ items: [procedure({ hand_off_when: 'A lawyer.' })] });
  window.location.hash = `#procedure-${pid(1)}`;
  renderPanel({ permissions: ['ai_assist:read', 'ai_settings:read'] });
  expect(await screen.findByText('A lawyer.')).toBeInTheDocument();
  expect(screen.queryByRole('textbox')).toBeNull();
  const buttons = screen.getAllByRole('button').map((b) => b.textContent);
  expect(buttons).toEqual(['Procedures', 'History']);
});
