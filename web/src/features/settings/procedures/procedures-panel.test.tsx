import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { settings } from '../ai-fixtures';
import { at, desk, draftsOn, lookupServer, pid, procedure, refused, renderPanel } from './procedures-fixtures';

// The dialog that tries procedures opens the report: the router is stood in for.
vi.mock('@tanstack/react-router', async (original) => ({ ...await original<typeof import('@tanstack/react-router')>(), useNavigate: () => vi.fn() }));

afterEach(() => { vi.unstubAllGlobals(); window.location.hash = ''; });

const press = (name: string | RegExp) => fireEvent.click(screen.getByRole('button', { name }));
const row = (name: string) => screen.getByRole('button', { name: `Open ${name}` }).closest('li') as HTMLElement;
const menu = (name: string, item: string) => { press(`Actions for ${name}`); fireEvent.click(screen.getByRole('menuitem', { name: item })); };
const patches = (api: ReturnType<typeof desk>) => api.sent.filter((s) => s.method === 'PATCH').map((s) => s.body);

const live = procedure({ name: 'Refund request', version: 1, live_version: 1, numbers_30d: { drafts: 42, sent: 31, corrected: 6, handed_off: 5, resolved: 28, cost_micro_usd: 1_240_000 } });
const newer = procedure({ id: pid(2), name: 'Late delivery', use_when: 'Where is the order.', version: 4, live_version: 3, numbers_30d: { drafts: 1, sent: 0, corrected: 0, handed_off: 0, resolved: 0, cost_micro_usd: null } });
const off = procedure({ id: pid(3), name: 'Change of address', last_replay: { run_id: pid(50), version: 1, at, used_for: 25, scored: 25 } });

test('with no procedure it says what one is and can start from an example', async () => {
  const api = desk();
  renderPanel();
  expect(await screen.findByRole('heading', { name: 'Tell AI how your team handles a request' })).toBeInTheDocument();
  press('Start from an example');
  expect(screen.getByLabelText('Name')).toHaveValue('Refund request');
  expect((screen.getByLabelText('Steps') as HTMLTextAreaElement).value).toContain('Look up the order');
  expect(api.sent).toEqual([]);
});

test('a reader with no procedures is told an admin can write one', async () => {
  desk();
  renderPanel({ permissions: ['ai_assist:read', 'ai_settings:read'] });
  expect(await screen.findByText('No procedure yet. An admin can write one here.')).toBeInTheDocument();
  expect(screen.getByText('Only admins can change AI settings.')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'New procedure' })).toBeNull();
});

test('rows say what is live, live first, and count the last 30 days', async () => {
  desk({ items: [off, newer, live] });
  renderPanel();
  await screen.findByRole('button', { name: 'Open Refund request' });
  const names = screen.getAllByRole('button', { name: /^Open / }).map((b) => b.textContent);
  expect(names).toEqual(['Late delivery', 'Refund request', 'Change of address']);
  expect(within(row('Refund request')).getByText('Live')).toBeInTheDocument();
  expect(within(row('Late delivery')).getByText('Live, version 3')).toBeInTheDocument();
  expect(within(row('Change of address')).getByText('Not live')).toBeInTheDocument();
  const numbers = within(row('Refund request')).getByRole('list', { name: 'Last 30 days' });
  expect(within(numbers).getByText('Last 30 days')).toBeInTheDocument();
  expect(within(numbers).getByRole('button', { name: '42 drafts: show conversations' })).toBeInTheDocument();
  expect(within(numbers).getByRole('button', { name: '31 sent almost as written: show conversations' })).toBeInTheDocument();
  expect(within(numbers).getByText('$1.24 AI cost')).toBeInTheDocument();
  // A zero is words, not a button; one draft is singular.
  const late = within(row('Late delivery'));
  expect(late.getByRole('button', { name: '1 draft: show conversations' })).toBeInTheDocument();
  expect(late.getByText('0 corrected')).toBeInTheDocument();
  expect(late.queryByRole('button', { name: /0 corrected/ })).toBeNull();
  // Never live: no line of numbers.
  expect(within(row('Change of address')).queryByText(/drafts/)).toBeNull();
  const tried = within(row('Change of address'));
  expect(tried.getByText(/Tried version 1 on Dec 24/)).toBeInTheDocument();
  expect(tried.getByRole('link', { name: 'See the report' })).toHaveAttribute('href', `/results/backtest/${pid(50)}`);
  expect(screen.getByText('3 of 50 procedures. 2 of 20 live.')).toBeInTheDocument();
});

test('a live procedure without drafts says so', async () => {
  desk({ items: [procedure({ live_version: 1 })] });
  renderPanel();
  expect(await screen.findByText('No drafts in 30 days')).toBeInTheDocument();
});

test('a newer saved version and a tool turned off are noted under the row', async () => {
  desk({ items: [procedure({ name: 'Late delivery', version: 4, live_version: 3, tools: [{ server_id: pid(9), server_label: 'Orders', tool: 'x', title: null, available: false, unavailable_reason: 'tool_off' }] }),
    newer] });
  renderPanel();
  expect(await screen.findByText('1 tool it uses is turned off in Lookups.')).toBeInTheDocument();
  press('Choose tools');
  expect(screen.getByRole('heading', { name: 'Late delivery' })).toBeInTheDocument();
});

test('the first procedure made live says what changes for lookups and Auto', async () => {
  const api = desk({ items: [procedure({ version: 2 })], servers: [lookupServer()] });
  renderPanel({ value: draftsOn('auto') });
  press(await screen.findByRole('button', { name: 'Make Refund request live' }) && 'Make Refund request live');
  const dialog = screen.getByRole('alertdialog', { name: 'Make “Refund request” live?' });
  expect(dialog).toHaveAttribute('aria-describedby');
  expect(document.getElementById(dialog.getAttribute('aria-describedby')!)!.textContent).toContain('AI follows it from the next draft');
  expect(within(dialog).getByText('A person checks and sends every reply that follows a procedure.')).toBeInTheDocument();
  expect(within(dialog).getByText('Lookups change.')).toBeInTheDocument();
  expect(within(dialog).getByText('AI can still send replies by itself when a request fits no procedure, as today.')).toBeInTheDocument();
  expect(within(dialog).getByText('Version 2 has not been tried on past conversations.')).toBeInTheDocument();
  expect(within(dialog).getByRole('button', { name: 'Cancel' })).toHaveFocus();
  fireEvent.click(within(dialog).getByRole('button', { name: 'Make live' }));
  await waitFor(() => expect(patches(api)).toEqual([{ updated_at: at, live: true }]));
  const said = await screen.findByText('Live now, version 2.');
  expect(said.closest('[role="status"]')).toContainElement(screen.getByText(/AI follows it from the next draft\./));
});

test('Cancel makes nothing live', async () => {
  const api = desk({ items: [procedure()] });
  renderPanel();
  fireEvent.click(await screen.findByRole('button', { name: 'Make Refund request live' }));
  fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Cancel' }));
  expect(screen.queryByRole('alertdialog')).toBeNull();
  expect(api.sent).toEqual([]);
});

test('a later version of a live one is named in the dialog', async () => {
  desk({ items: [newer] });
  renderPanel();
  fireEvent.click(await screen.findByRole('button', { name: 'Make version 4 live' }));
  const dialog = screen.getByRole('alertdialog', { name: 'Make version 4 of “Late delivery” live?' });
  expect(within(dialog).getByText('AI follows version 4 instead of version 3 from the next draft.')).toBeInTheDocument();
  expect(within(dialog).queryByText('Lookups change.')).toBeNull();
});

test('a version already tried needs no warning', async () => {
  desk({ items: [off, procedure({ live_version: 1 })] });
  renderPanel();
  fireEvent.click(await screen.findByRole('button', { name: 'Make Change of address live' }));
  expect(within(screen.getByRole('alertdialog')).queryByText(/has not been tried/)).toBeNull();
});

test('a live procedure is turned off at once and Undo turns it on without a dialog', async () => {
  const api = desk({ items: [live, newer] });
  renderPanel({ value: draftsOn('auto') });
  await screen.findByRole('button', { name: 'Open Refund request' });
  menu('Refund request', 'Turn off');
  expect(screen.queryByRole('alertdialog')).toBeNull();
  const said = await within(row('Refund request')).findByText('Turned off.');
  expect(said.closest('[role="status"]')!.textContent).toContain('AI may now answer these requests by itself.');
  expect(patches(api)).toEqual([{ updated_at: live.updated_at, live: false }]);
  fireEvent.click(within(row('Refund request')).getByRole('button', { name: 'Undo' }));
  expect(screen.queryByRole('alertdialog')).toBeNull();
  await waitFor(() => expect(patches(api)).toHaveLength(2));
  expect(patches(api)[1]).toMatchObject({ live: true });
  await within(row('Refund request')).findByText('Live');
});

test('turning off the last live procedure says lookups go back', async () => {
  desk({ items: [live], servers: [lookupServer()] });
  renderPanel();
  await screen.findByRole('button', { name: 'Open Refund request' });
  menu('Refund request', 'Turn off');
  expect(await screen.findByText(/No procedure is live now, so AI uses every tool allowed in Lookups again\./)).toBeInTheDocument();
});

test('turning off a procedure with a newer version asks first, with no Undo', async () => {
  const api = desk({ items: [newer] });
  renderPanel();
  await screen.findByRole('button', { name: 'Open Late delivery' });
  menu('Late delivery', 'Turn off');
  const dialog = screen.getByRole('alertdialog', { name: 'Turn off “Late delivery”?' });
  expect(within(dialog).getByText('AI stops following version 3 now. Turning it on again uses version 4.')).toBeInTheDocument();
  expect(within(dialog).getByRole('button', { name: 'Cancel' })).toHaveFocus();
  fireEvent.click(within(dialog).getByRole('button', { name: 'Turn off' }));
  await within(row('Late delivery')).findByText('Turned off.');
  expect(patches(api)).toEqual([{ updated_at: newer.updated_at, live: false }]);
  expect(within(row('Late delivery')).queryByRole('button', { name: 'Undo' })).toBeNull();
});

test('a change refused elsewhere is said in the row', async () => {
  desk({ items: [live], answer: (s) => (s.method === 'PATCH' ? refused('changed_elsewhere', 'Someone changed it.') : undefined) });
  renderPanel();
  await screen.findByRole('button', { name: 'Open Refund request' });
  menu('Refund request', 'Turn off');
  expect(await within(row('Refund request')).findByText('Someone changed it.')).toBeInTheDocument();
});

test('a procedure that is not live goes to the trash at once, and Undo brings it back not live', async () => {
  const api = desk({ items: [off, live] });
  renderPanel();
  await screen.findByRole('button', { name: 'Open Change of address' });
  menu('Change of address', 'Move to trash');
  const said = await screen.findByText('Moved Change of address to the trash.');
  expect(said.closest('[role="status"]')).toHaveFocus();
  expect(screen.queryByRole('button', { name: 'Open Change of address' })).toBeNull();
  expect(api.sent[0]!.method).toBe('DELETE');
  expect(api.sent[0]!.path).toContain(`updated_at=${encodeURIComponent(off.updated_at)}`);
  press('Undo');
  expect(await screen.findByText('Restored Change of address. It is not live.')).toBeInTheDocument();
  const restore = api.sent.find((s) => s.path.endsWith('/restore'))!;
  expect(restore.key).toBeTruthy();
});

test('moving a live procedure to the trash asks first', async () => {
  const api = desk({ items: [live] });
  renderPanel();
  await screen.findByRole('button', { name: 'Open Refund request' });
  menu('Refund request', 'Move to trash');
  const dialog = screen.getByRole('alertdialog', { name: 'Move “Refund request” to the trash?' });
  expect(api.sent).toEqual([]);
  fireEvent.click(within(dialog).getByRole('button', { name: 'Move to trash' }));
  expect(await screen.findByText('Moved Refund request to the trash.')).toBeInTheDocument();
});

test('the trash restores, and says when the name is taken', async () => {
  const gone = procedure({ id: pid(7), name: 'Warranty claim', deleted_at: at, purges_at: '2027-01-20T10:00:00Z' });
  desk({ items: [live], trashed: [gone], answer: (s) => (s.path.endsWith('/restore') ? refused('procedure_name_taken', 'taken') : undefined) });
  renderPanel();
  fireEvent.click(await screen.findByRole('button', { name: 'Trash' }));
  const trash = await screen.findByRole('region', { name: 'Trash' });
  expect(within(trash).getByText('Deleted procedures stay here for 30 days.')).toBeInTheDocument();
  fireEvent.click(await within(trash).findByRole('button', { name: 'Restore Warranty claim' }));
  expect(await within(trash).findByText('Another procedure is called Warranty claim now. Rename that one, then restore this.')).toBeInTheDocument();
});

test('a number opens the conversations behind it', async () => {
  desk({ items: [live], answer: (s) => (s.path.includes('/drafts?') ? new Response(JSON.stringify({ items: [{ draft_id: pid(60), conversation_id: pid(61), number: 1042, subject: 'Desk arrived bent', version: 3,
    result: 'corrected', handed_off: false, resolved: false, ready_at: at }], next_before: null }), { headers: { 'Content-Type': 'application/json' } }) : undefined) });
  renderPanel();
  fireEvent.click(await screen.findByRole('button', { name: '6 corrected: show conversations' }));
  const sheet = screen.getByRole('dialog', { name: 'Refund request: 6 corrected' });
  expect(within(sheet).getByText('Last 30 days. Your team changed the draft before sending, or wrote its own reply.')).toBeInTheDocument();
  const link = await within(sheet).findByRole('link', { name: 'Desk arrived bent' });
  expect(link).toHaveAttribute('href', `/conversations/${pid(61)}`);
  expect(within(sheet).getByText('#1042 · version 3 · Dec 24, 2026')).toBeInTheDocument();
});

test('without conversations:read the numbers are plain words', async () => {
  desk({ items: [live] });
  renderPanel({ permissions: ['ai_assist:read', 'ai_settings:read', 'ai_settings:update'] });
  expect(await screen.findByText('6 corrected')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /6 corrected/ })).toBeNull();
});

test('a full list keeps New off and says why', async () => {
  desk({ items: [procedure(), procedure({ id: pid(2), name: 'B' })], limit: 2 });
  renderPanel();
  const add = await screen.findByRole('button', { name: 'New procedure' });
  expect(add).toBeDisabled();
  const why = document.getElementById(add.getAttribute('aria-describedby')!)!;
  expect(why.textContent).toContain('2 of 2 procedures.');
  expect(why.textContent).toContain('Move one to the trash to add another.');
});

test('the most procedures live says to turn one off first', async () => {
  const api = desk({ items: [live, procedure({ id: pid(2), name: 'B' })], liveLimit: 1 });
  renderPanel();
  fireEvent.click(await screen.findByRole('button', { name: 'Make B live' }));
  expect(await within(row('B')).findByText('1 procedures are live, the most there can be. Turn one off first.')).toBeInTheDocument();
  expect(screen.queryByRole('alertdialog')).toBeNull();
  expect(api.sent).toEqual([]);
});

test('the notices say what stops procedures, the first that applies', async () => {
  desk({ items: [procedure()] });
  const none = renderPanel({ value: settings() });
  expect(await screen.findByText('Connect an AI provider first.')).toBeInTheDocument();
  press('Open Providers');
  expect(none.onOpenProviders).toHaveBeenCalled();
  none.unmount();
  desk({ items: [procedure()] });
  const off2 = renderPanel({ value: settings({ server: { kind: 'anthropic', label: 'AI', models: {} } }) });
  expect(await screen.findByText('Reply drafts are off, so no procedure is used.')).toBeInTheDocument();
  press('Open Features');
  expect(off2.onOpenFeatures).toHaveBeenCalled();
});

test('a list that cannot be read says so and reads again', async () => {
  let fail = true;
  desk({ items: [procedure()], answer: (s) => (s.path === '/api/v1/ai/procedures' && fail ? refused('x', 'x', 500) : undefined) });
  renderPanel();
  expect(await screen.findByText('Procedures could not be loaded.')).toBeInTheDocument();
  fail = false;
  press('Try again');
  expect(await screen.findByRole('button', { name: 'Open Refund request' })).toBeInTheDocument();
});

test('the address of a procedure opens it; a gone one says so', async () => {
  desk({ items: [procedure()] });
  window.location.hash = `#procedure-${pid(1)}`;
  const first = renderPanel();
  expect(await screen.findByRole('heading', { name: 'Refund request' })).toBeInTheDocument();
  first.unmount();
  desk({ items: [procedure()] });
  window.location.hash = `#procedure-${pid(8)}`;
  renderPanel();
  expect(await screen.findByText('This procedure is no longer here.')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Open Refund request' })).toBeInTheDocument();
});

// The dialog comes with the backtest's own chunk, read the first time.
const tryDialog = () => screen.findByRole('dialog', { name: 'Try on past conversations' }, { timeout: 5000 });
const tickedIn = (dialog: HTMLElement) => within(dialog).getAllByRole('checkbox').filter((box) => (box as HTMLInputElement).checked).map((box) => box.closest('label')?.firstElementChild?.nextElementSibling?.firstChild?.textContent?.trim());

test('every procedure can be tried from the head of the list, and one from its row', async () => {
  desk({ items: [live, off] });
  renderPanel();
  await screen.findByRole('button', { name: 'Open Refund request' });
  press('Try on past conversations');
  expect(tickedIn(await tryDialog())).toEqual(['Refund request', 'Change of address']);
  fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  menu('Change of address', 'Try on past conversations');
  expect(tickedIn(await tryDialog())).toEqual(['Change of address']);
});

test('“Try it first” leaves the Make live dialog for the try of that procedure', async () => {
  // Only a version not tried yet is offered the try.
  desk({ items: [live, { ...off, last_replay: null }] });
  renderPanel();
  await screen.findByRole('button', { name: 'Open Refund request' });
  press('Make Change of address live');
  press('Try it first');
  expect(tickedIn(await tryDialog())).toEqual(['Change of address']);
  expect(screen.queryByRole('alertdialog')).toBeNull();
});

test('the editor saves what was typed, then tries it', async () => {
  const api = desk({ items: [off] });
  renderPanel();
  fireEvent.click(await screen.findByRole('button', { name: 'Open Change of address' }));
  fireEvent.change(screen.getByLabelText('Steps'), { target: { value: 'Ask for the new address.' } });
  press('Try on past conversations');
  expect(tickedIn(await tryDialog())).toEqual(['Change of address']);
  expect(patches(api)).toEqual([expect.objectContaining({ steps: 'Ask for the new address.' })]);
});

test('a reader is offered no try', async () => {
  desk({ items: [live] });
  renderPanel({ permissions: ['ai_assist:read', 'ai_settings:read'] });
  await screen.findByText('Refund request');
  expect(screen.queryByRole('button', { name: 'Try on past conversations' })).toBeNull();
});
