import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, expect, test, vi } from 'vitest';
import { InvalidRequestError, PermissionError } from '../../../api/client';
import { PermissionsContext } from '../../../lib/permissions-context';
import { TimeLog } from './time-log';

const api = vi.hoisted(() => ({ timeEntries: vi.fn() }));
vi.mock('../../../api/client', async (original) => ({ ...await original<typeof import('../../../api/client')>(), api }));
const calls = vi.hoisted(() => ({ log: vi.fn(), update: vi.fn(), remove: vi.fn(), restore: vi.fn(), deleted: vi.fn() }));
vi.mock('./time-api', async (original) => ({ ...await original<typeof import('./time-api')>(), timeApi: calls }));

let conversationNumber = 0;
// A conversation of its own for each test: a draft stays with its conversation for the session.
let conversationId = '';

const entry = (id: number, value: Partial<Record<string, unknown>> = {}) => ({
  id: `00000000-0000-4000-8000-${String(id).padStart(12, '0')}`, conversation_id: conversationId, agent_id: null, agent_name: 'Alice Agent', minutes: 30, note: '',
  billable: true, executed_at: '2026-12-22T12:00:00Z', updated_at: null, token_label: null, imported: false, editable: true, ...value,
});
const list = (items: unknown[], deleted_count = 0) => ({ items, deleted_count });

const newClient = () => new QueryClient({ defaultOptions: { queries: { retry: false } } });
const draw = (permissions?: string[], client = newClient()) => render(<QueryClientProvider client={client}>
  <PermissionsContext.Provider value={permissions}>
    <textarea aria-label="Reply" />
    {/* The details drawer closes on Escape unless what is inside it takes the key. */}
    <aside onKeyDown={(event) => { if (event.key === 'Escape') closed(); }}><TimeLog conversationId={conversationId} timezone="UTC" /></aside>
  </PermissionsContext.Provider>
</QueryClientProvider>);
const closed = vi.fn();

const field = () => screen.getByRole('textbox', { name: 'Time' });
const type = (value: string) => fireEvent.change(field(), { target: { value } });
const enter = () => fireEvent.submit(field().closest('form')!);
const said = () => document.querySelector<HTMLElement>('.time-said[aria-live="polite"]')!;

beforeEach(() => {
  conversationId = `10000000-0000-4000-8000-${String(++conversationNumber).padStart(12, '0')}`;
  for (const call of [api.timeEntries, ...Object.values(calls), closed]) call.mockReset();
  api.timeEntries.mockResolvedValue(list([]));
  vi.useFakeTimers({ toFake: ['Date'], now: new Date('2026-12-24T10:00:00Z') });
  return () => vi.useRealTimers();
});

test('at rest it is one row: nothing logged, no buttons', async () => {
  draw();
  await waitFor(() => expect(api.timeEntries).toHaveBeenCalledWith(conversationId));
  expect(field()).toHaveAttribute('placeholder', 'Log time');
  expect(screen.queryByRole('button')).toBeNull();
});

test('Enter logs what was typed, says so, and offers Undo, which deletes it and then brings it back', async () => {
  calls.log.mockResolvedValue(entry(1, { minutes: 90, note: 'Call' }));
  calls.remove.mockResolvedValue(entry(1, { minutes: 90 }));
  calls.restore.mockResolvedValue(entry(1, { minutes: 90 }));
  draw();
  type('1h30');
  expect(screen.getByRole('button', { name: 'Log 1 h 30 min' })).toBeInTheDocument();
  fireEvent.change(screen.getByRole('textbox', { name: 'Note (optional)' }), { target: { value: 'Call' } });
  enter();
  expect(await within(said()).findByText('Logged 1 h 30 min.')).toBeInTheDocument();
  expect(calls.log).toHaveBeenCalledWith(conversationId, { minutes: 90, note: 'Call', billable: true }, expect.any(String));
  expect(field()).toHaveValue('');
  await waitFor(() => expect(field()).toHaveFocus());
  expect(screen.queryByRole('textbox', { name: 'Note (optional)' })).toBeNull();

  const undo = () => within(said()).getByRole('button', { name: 'Undo' });
  undo().focus();
  fireEvent.click(undo());
  expect(await within(said()).findByText('Deleted 1 h 30 min.')).toBeInTheDocument();
  expect(calls.remove).toHaveBeenCalledWith(conversationId, entry(1).id);
  expect(undo()).toHaveFocus();
  fireEvent.click(undo());
  expect(await within(said()).findByText('Restored 1 h 30 min.')).toBeInTheDocument();
  expect(calls.restore).toHaveBeenCalledWith(conversationId, entry(1).id);
});

test('what cannot be read is refused before it is sent, and stays in the field', () => {
  draw();
  type('soon');
  expect(screen.getByRole('button', { name: 'Log time' })).toBeInTheDocument();
  enter();
  expect(screen.getByRole('alert')).toHaveTextContent('Write a time like 30, 1h 30m or 1:30.');
  expect(field()).toHaveValue('soon');
  expect(field()).toHaveAttribute('aria-invalid', 'true');
  type('0');
  enter();
  expect(screen.getByRole('alert')).toHaveTextContent('Log at least 1 minute.');
  type('30h');
  enter();
  expect(screen.getByRole('alert')).toHaveTextContent('One entry holds up to 24 h. Log the rest in another entry.');
  expect(calls.log).not.toHaveBeenCalled();
});

test('a day in the past is sent as its noon; a day after today is refused', async () => {
  calls.log.mockResolvedValue(entry(2));
  draw();
  type('30');
  fireEvent.click(screen.getByRole('button', { name: 'Date worked: today. Change' }));
  const day = screen.getByLabelText('Date worked');
  expect(day).toHaveAttribute('max', '2026-12-24');
  fireEvent.change(day, { target: { value: '2026-12-25' } });
  enter();
  expect(screen.getByRole('alert')).toHaveTextContent('Pick today or an earlier day.');
  fireEvent.change(day, { target: { value: '2026-12-20' } });
  enter();
  await waitFor(() => expect(calls.log).toHaveBeenCalledWith(conversationId, { minutes: 30, note: '', billable: true, executed_at: '2026-12-20T12:00:00.000Z' }, expect.any(String)));
});

test('a failed save keeps everything typed and says why; the retry goes under the same key', async () => {
  calls.log.mockRejectedValueOnce(new Error('API 502')).mockRejectedValueOnce(new InvalidRequestError('note is at most 2000 characters')).mockResolvedValue(entry(3));
  draw();
  type('30');
  enter();
  expect(await screen.findByRole('alert')).toHaveTextContent('Could not confirm this was logged. Check the list below, then try again.');
  expect(field()).toHaveValue('30');
  enter();
  await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('note is at most 2000 characters'));
  enter();
  await waitFor(() => expect(field()).toHaveValue(''));
  expect(new Set(calls.log.mock.calls.map((call) => call[2])).size).toBe(1);
});

test('Enter does nothing while an input method is composing', () => {
  draw();
  type('30');
  expect(fireEvent.keyDown(field(), { key: 'Enter', isComposing: true })).toBe(false);
});

test('Escape drops a draft and keeps the drawer open; with no draft the drawer takes it', async () => {
  draw();
  type('30');
  fireEvent.keyDown(field(), { key: 'Escape' });
  expect(field()).toHaveValue('');
  expect(closed).not.toHaveBeenCalled();
  fireEvent.keyDown(field(), { key: 'Escape' });
  expect(closed).toHaveBeenCalledTimes(1);
});

test('the total opens the entries, newest first, five at a time', async () => {
  api.timeEntries.mockResolvedValue(list([1, 2, 3, 4, 5, 6].map((n) => entry(n, { minutes: n, executed_at: `2026-12-0${n}T12:00:00Z`, agent_name: `Agent ${n}` }))));
  draw();
  const total = await screen.findByRole('button', { name: /^Logged 21 min$/ });
  expect(total).toHaveAttribute('aria-expanded', 'false');
  fireEvent.click(total);
  const rows = () => within(screen.getByRole('list', { name: 'Time entries' })).getAllByRole('listitem');
  expect(rows()).toHaveLength(5);
  expect(rows()[0]).toHaveTextContent('Agent 6');
  fireEvent.click(screen.getByRole('button', { name: 'Show all 6 entries' }));
  expect(rows()).toHaveLength(6);
});

test('an entry says who, through what, and whether it was imported or edited', async () => {
  api.timeEntries.mockResolvedValue(list([entry(1, { token_label: 'Claude', billable: false, updated_at: '2026-12-23T12:00:00Z', imported: true, editable: false })]));
  draw();
  fireEvent.click(await screen.findByRole('button', { name: /^Logged/ }));
  const row = screen.getByRole('listitem');
  expect(row).toHaveTextContent('Alice Agent via Claude · Not billable · Imported · Edited');
  expect(within(row).queryByRole('button')).toBeNull();
});

test('editing sends only what changed, and an untouched form sends nothing', async () => {
  api.timeEntries.mockResolvedValue(list([entry(1, { minutes: 90, note: 'Call' })]));
  calls.update.mockResolvedValue(entry(1, { minutes: 60, note: 'Call', updated_at: '2026-12-24T10:00:00Z' }));
  draw();
  fireEvent.click(await screen.findByRole('button', { name: /^Logged/ }));
  fireEvent.click(screen.getByRole('button', { name: 'Edit 1 h 30 min, Dec 22' }));
  let form = screen.getByRole('form', { name: 'Edit 1 h 30 min, Dec 22' });
  expect(within(form).getByRole('textbox', { name: 'Time' })).toHaveValue('1 h 30 min');
  fireEvent.submit(form);
  expect(calls.update).not.toHaveBeenCalled();
  await waitFor(() => expect(screen.getByRole('button', { name: 'Edit 1 h 30 min, Dec 22' })).toHaveFocus());
  fireEvent.click(screen.getByRole('button', { name: 'Edit 1 h 30 min, Dec 22' }));
  form = screen.getByRole('form', { name: 'Edit 1 h 30 min, Dec 22' });
  fireEvent.change(within(form).getByRole('textbox', { name: 'Time' }), { target: { value: '1h' } });
  fireEvent.submit(form);
  await waitFor(() => expect(calls.update).toHaveBeenCalledWith(conversationId, entry(1).id, { minutes: 60 }));
  expect(await screen.findByText('Saved 1 h.')).toBeInTheDocument();
});

test('Delete asks nothing, moves the focus to Undo, and the deleted entry can be restored from Deleted', async () => {
  api.timeEntries.mockResolvedValueOnce(list([entry(1, { minutes: 90 })])).mockResolvedValue(list([], 1));
  calls.remove.mockResolvedValue(entry(1, { minutes: 90 }));
  calls.deleted.mockResolvedValue(list([entry(1, { minutes: 90 })], 1));
  calls.restore.mockResolvedValue(entry(1, { minutes: 90 }));
  draw();
  fireEvent.click(await screen.findByRole('button', { name: /^Logged/ }));
  fireEvent.click(screen.getByRole('button', { name: 'Delete 1 h 30 min, Dec 22' }));
  expect(await within(said()).findByText('Deleted 1 h 30 min.')).toBeInTheDocument();
  await waitFor(() => expect(within(said()).getByRole('button', { name: 'Undo' })).toHaveFocus());
  expect(await screen.findByRole('button', { name: /^Logged 0 min$/ })).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Deleted (1)' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Restore 1 h 30 min, Dec 22' }));
  expect(await within(said()).findByText('Restored 1 h 30 min.')).toBeInTheDocument();
});

test('a delete that fails stays on the entry and says so', async () => {
  api.timeEntries.mockResolvedValue(list([entry(1)]));
  calls.remove.mockRejectedValue(new Error('API 500'));
  draw();
  fireEvent.click(await screen.findByRole('button', { name: /^Logged/ }));
  fireEvent.click(screen.getByRole('button', { name: 'Delete 30 min, Dec 22' }));
  expect(await within(screen.getByRole('listitem')).findByRole('alert')).toHaveTextContent('Not deleted. Try again.');
});

test('a role that may not change conversations reads the time and nothing else', async () => {
  api.timeEntries.mockResolvedValue(list([entry(1, { editable: false })], 2));
  draw(['conversations:read']);
  fireEvent.click(await screen.findByRole('button', { name: /^Logged/ }));
  expect(screen.queryByRole('textbox', { name: 'Time' })).toBeNull();
  expect(screen.queryByRole('button', { name: /Deleted/ })).toBeNull();
});

test('such a role sees nothing where no time is logged', async () => {
  const { container } = draw(['conversations:read']);
  await waitFor(() => expect(api.timeEntries).toHaveBeenCalled());
  await new Promise((done) => setTimeout(done, 0));
  expect(container.querySelector('aside')).toBeEmptyDOMElement();
});

test('a list that does not load says so, and logging still works', async () => {
  api.timeEntries.mockRejectedValueOnce(new Error('API 500')).mockResolvedValue(list([entry(1)]));
  draw();
  expect(await screen.findByRole('alert')).toHaveTextContent('Logged time did not load.');
  expect(field()).toBeEnabled();
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(await screen.findByRole('button', { name: /^Logged 30 min$/ })).toBeInTheDocument();
});

// An answer the test sends when it chooses.
const later = <T,>() => {
  let ok!: (value: T) => void;
  let fail!: (error: Error) => void;
  const promise = new Promise<T>((resolve, reject) => { ok = resolve; fail = reject; });
  return { promise, ok, fail };
};
const tick = () => act(async () => { await new Promise((done) => setTimeout(done, 20)); });
const open = async () => fireEvent.click(await screen.findByRole('button', { name: /^Logged/ }));
const reply = () => screen.getByRole('textbox', { name: 'Reply' });
const pickDay = () => {
  fireEvent.click(screen.getByRole('button', { name: 'Date worked: today. Change' }));
  return screen.getByLabelText('Date worked');
};

test('typing the time again after a day was picked stays in Time', () => {
  draw();
  type('30');
  const day = pickDay();
  expect(day).toHaveFocus();
  fireEvent.change(day, { target: { value: '2026-12-20' } });
  field().focus();
  type('');
  type('4');
  expect(field()).toHaveFocus();
});

test.each(['', '0026-12-20'])('a day that reads %j is refused, not logged as today or a century away', async (value) => {
  draw();
  type('30');
  const day = pickDay();
  fireEvent.change(day, { target: { value: '2026-12-20' } });
  fireEvent.change(day, { target: { value } });
  enter();
  expect(screen.getByRole('alert')).toHaveTextContent('Pick a full date, with a four-digit year.');
  expect(calls.log).not.toHaveBeenCalled();
});

test('left while saving and opened again: it shows saving, sends nothing twice, and is empty once saved', async () => {
  const save = later<unknown>();
  calls.log.mockReturnValue(save.promise);
  const first = draw();
  type('30');
  enter();
  first.unmount();
  draw();
  expect(field()).toBeDisabled();
  enter();
  expect(calls.log).toHaveBeenCalledTimes(1);
  save.ok(entry(1));
  expect(await within(said()).findByText('Logged 30 min.')).toBeInTheDocument();
  expect(field()).toHaveValue('');
});

test('a draft stays with its conversation, and a retry after leaving goes under the same key', async () => {
  calls.log.mockRejectedValueOnce(new Error('network')).mockResolvedValue(entry(1));
  const first = draw();
  type('30');
  enter();
  await tick();
  first.unmount();
  draw();
  expect(field()).toHaveValue('30');
  enter();
  await tick();
  expect(calls.log).toHaveBeenCalledTimes(2);
  expect(calls.log.mock.calls[1]![2]).toBe(calls.log.mock.calls[0]![2]);
});

test('an answer that arrives while a reply is being typed leaves the cursor there', async () => {
  const save = later<unknown>();
  calls.log.mockReturnValue(save.promise);
  draw();
  type('30');
  enter();
  reply().focus();
  save.ok(entry(1));
  await tick();
  expect(reply()).toHaveFocus();
});

test('a second press on Delete or Undo sends nothing more, and neither takes the cursor from a reply', async () => {
  api.timeEntries.mockResolvedValue(list([entry(1)]));
  const gone = later<unknown>();
  calls.remove.mockReturnValue(gone.promise);
  calls.restore.mockReturnValue(new Promise(() => {}));
  draw();
  await open();
  const press = screen.getByRole('button', { name: 'Delete 30 min, Dec 22' });
  fireEvent.click(press);
  fireEvent.click(press);
  expect(calls.remove).toHaveBeenCalledTimes(1);
  reply().focus();
  gone.ok(entry(1));
  await tick();
  expect(reply()).toHaveFocus();
  const undo = within(said()).getByRole('button', { name: 'Undo' });
  fireEvent.click(undo);
  fireEvent.click(undo);
  expect(calls.restore).toHaveBeenCalledTimes(1);
});

test('Enter in the note is a new line; with Ctrl it logs', async () => {
  calls.log.mockResolvedValue(entry(1));
  draw();
  type('30');
  const note = screen.getByRole('textbox', { name: 'Note (optional)' });
  expect(fireEvent.keyDown(note, { key: 'Enter' })).toBe(true);
  expect(calls.log).not.toHaveBeenCalled();
  fireEvent.keyDown(note, { key: 'Enter', ctrlKey: true });
  await waitFor(() => expect(calls.log).toHaveBeenCalledTimes(1));
});

test('the Escape of an input method keeps the draft and the drawer', () => {
  draw();
  type('30');
  const note = screen.getByRole('textbox', { name: 'Note (optional)' });
  fireEvent.change(note, { target: { value: 'long note' } });
  fireEvent.keyDown(note, { key: 'Escape', isComposing: true });
  expect(field()).toHaveValue('30');
  expect(note).toHaveValue('long note');
  expect(closed).not.toHaveBeenCalled();
});

async function editing(minutes: number) {
  draw();
  await open();
  fireEvent.click(screen.getByRole('button', { name: `Edit ${minutes} min, Dec 22` }));
  return screen.getByRole('form', { name: `Edit ${minutes} min, Dec 22` });
}

test('a new day is sent when editing, and a day after today or half typed is refused', async () => {
  api.timeEntries.mockResolvedValue(list([entry(1)]));
  calls.update.mockResolvedValue(entry(1));
  const form = await editing(30);
  const day = within(form).getByLabelText('Date');
  fireEvent.change(day, { target: { value: '2026-12-25' } });
  fireEvent.submit(form);
  expect(within(form).getByRole('alert')).toHaveTextContent('Pick today or an earlier day.');
  fireEvent.change(day, { target: { value: '' } });
  fireEvent.submit(form);
  expect(within(form).getByRole('alert')).toHaveTextContent('Pick a full date, with a four-digit year.');
  expect(calls.update).not.toHaveBeenCalled();
  fireEvent.change(day, { target: { value: '2026-12-20' } });
  fireEvent.submit(form);
  await waitFor(() => expect(calls.update).toHaveBeenCalledWith(conversationId, entry(1).id, { executed_at: '2026-12-20T12:00:00.000Z' }));
});

test.each([
  ['the request does not get through', new Error('network'), 'Not saved. Your changes are still here; try again.'],
  ['the entry is someone else’s', new PermissionError('Only its author or an admin changes this entry.', { code: 'not_your_time_entry' }), 'Only its author or an admin changes this entry.'],
])('when %s the edit says so and keeps what was typed', async (_name, error, text) => {
  api.timeEntries.mockResolvedValue(list([entry(1)]));
  calls.update.mockRejectedValue(error);
  const form = await editing(30);
  fireEvent.change(within(form).getByRole('textbox', { name: 'Time' }), { target: { value: '45' } });
  fireEvent.submit(form);
  expect(await within(form).findByRole('alert')).toHaveTextContent(text);
  expect(within(form).getByRole('textbox', { name: 'Time' })).toHaveValue('45');
});

test('while one entry is being saved, no other opens over its form, so a failure is still told', async () => {
  api.timeEntries.mockResolvedValue(list([entry(1, { minutes: 10 }), entry(2, { minutes: 20 })]));
  const save = later<unknown>();
  calls.update.mockReturnValue(save.promise);
  const form = await editing(10);
  fireEvent.change(within(form).getByRole('textbox', { name: 'Time' }), { target: { value: '15' } });
  fireEvent.submit(form);
  expect(screen.getByRole('button', { name: 'Edit 20 min, Dec 22' })).toBeDisabled();
  save.fail(new Error('network'));
  expect(await within(form).findByRole('alert')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Edit 20 min, Dec 22' })).toBeEnabled();
});

test('logging time has the report read again', async () => {
  calls.log.mockResolvedValue(entry(1));
  const client = newClient();
  client.setQueryData(['time-report', '2026-11-25', '2026-12-24'], {});
  draw(undefined, client);
  type('30');
  enter();
  await waitFor(() => expect(client.getQueryState(['time-report', '2026-11-25', '2026-12-24'])!.isInvalidated).toBe(true));
});

test.each([
  ['Cancel', () => fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))],
  ['Escape', () => fireEvent.keyDown(field(), { key: 'Escape' })],
])('%s after a lost answer ends that press: the same time typed again is a new entry', async (_name, drop) => {
  calls.log.mockRejectedValueOnce(new Error('network')).mockResolvedValue(entry(1));
  draw();
  type('30');
  enter();
  await tick();
  drop();
  type('30');
  enter();
  await tick();
  expect(calls.log).toHaveBeenCalledTimes(2);
  expect(calls.log.mock.calls[1]![2]).not.toBe(calls.log.mock.calls[0]![2]);
});

test.each([
  ['the connection broke', new TypeError('Failed to fetch')],
  ['the server failed', new Error('API 502')],
])('when %s after the entry was stored, it is read and shown before the person is told', async (_name, error) => {
  api.timeEntries.mockResolvedValueOnce(list([])).mockResolvedValue(list([entry(1, { minutes: 23 })]));
  calls.log.mockRejectedValue(error);
  const client = newClient();
  client.setQueryData(['time-report', 'from', 'to'], {});
  draw(undefined, client);
  await waitFor(() => expect(api.timeEntries).toHaveBeenCalled());
  type('23');
  enter();
  expect(await screen.findByRole('alert')).toHaveTextContent('Could not confirm this was logged. Check the list below, then try again.');
  expect(screen.getByRole('button', { name: 'Logged 23 min' })).toHaveAttribute('aria-expanded', 'true');
  expect(screen.getByRole('button', { name: 'Delete 23 min, Dec 22' })).toBeInTheDocument();
  expect(field()).toHaveValue('23');
  expect(client.getQueryState(['time-report', 'from', 'to'])!.isInvalidated).toBe(true);
});

test.each([
  ['with its reason', new InvalidRequestError('note is at most 2000 characters'), 'note is at most 2000 characters'],
  ['with no sentence', new Error('API 403'), 'Not logged. Your entry is still here; try again.'],
])('a refusal %s is said as before, with nothing read again', async (_name, error, text) => {
  calls.log.mockRejectedValue(error);
  draw();
  await waitFor(() => expect(api.timeEntries).toHaveBeenCalled());
  type('23');
  enter();
  expect(await screen.findByRole('alert')).toHaveTextContent(text);
  expect(api.timeEntries).toHaveBeenCalledTimes(1);
});
