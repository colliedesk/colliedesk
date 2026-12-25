import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { PermissionsContext } from '../../../lib/permissions-context';
import { SettingsEditsProvider } from '../settings-edits';
import { procedureMessages as m } from './procedure-messages';
import { ProceduresPanel } from './procedures-panel';
import { at, desk, draftsOn, everything, lookupServer, pid, procedure, refused } from './procedures-fixtures';

// What keeps typed text and a colleague's work, and what a dialog may say (#825).

afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks(); window.location.hash = ''; });

function mount(value = draftsOn()) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  client.setQueryData(['me'], { id: 'me', timezone: 'UTC', workspace: { sandbox: false } });
  const onOpenLookups = vi.fn();
  render(<QueryClientProvider client={client}><PermissionsContext.Provider value={everything}><SettingsEditsProvider>
    <ProceduresPanel settings={value} timezone="UTC" onOpenProviders={vi.fn()} onOpenFeatures={vi.fn()} onOpenLookups={onOpenLookups} /></SettingsEditsProvider></PermissionsContext.Provider></QueryClientProvider>);
  return { client, onOpenLookups };
}
const press = (name: string | RegExp) => fireEvent.click(screen.getByRole('button', { name }));
const open = async (name: string) => fireEvent.click(await screen.findByRole('button', { name: `Open ${name}` }));
const type = (value: string) => fireEvent.change(screen.getByLabelText('Steps'), { target: { value } });
const dialog = () => screen.getByRole('alertdialog');
const settle = () => act(async () => { await new Promise((done) => setTimeout(done, 30)); });
const second = (change = {}) => procedure({ id: pid(2), name: 'Late delivery', ...change });

test('Make live from the editor goes with what the editor read, so a colleague’s save is not overwritten', async () => {
  const api = desk({ items: [procedure()], answer: (s) => (s.method === 'PATCH' && (s.body as { updated_at: string }).updated_at !== api.state.items[0]!.updated_at
    ? refused('changed_elsewhere', 'Someone else changed it.') : undefined) });
  const { client } = mount();
  await open('Refund request');
  api.state.items = [procedure({ version: 2, steps: 'theirs', updated_at: '2026-12-24T11:00:00Z' })];
  await act(async () => { await client.refetchQueries({ queryKey: ['ai-procedures'] }); });
  await settle();
  press('Make live');
  fireEvent.click(within(dialog()).getByRole('button', { name: 'Make live' }));
  expect(await screen.findByText(m.conflict)).toBeInTheDocument();
  expect(api.state.items[0]!.live_version).toBeNull();
});

test('Restore version asks before it drops typed text', async () => {
  const version = (n: number) => ({ version: n, kind: 'edit', restored_from_version: null, changed_by: null, token: null, created_at: at, name: 'Refund request', use_when: 'x', steps: `steps ${n}`, hand_off_when: '', tools: [] });
  const api = desk({ items: [procedure({ version: 2 })], answer: (s) => (s.path.endsWith('/versions') ? new Response(JSON.stringify({ items: [version(2), version(1)], next_before_version: null }), { headers: { 'Content-Type': 'application/json' } }) : undefined) });
  const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false);
  mount();
  await open('Refund request');
  type('Typed and not saved.');
  press('History');
  fireEvent.click(await screen.findByRole('button', { name: /Restore/ }));
  await settle();
  expect(confirm).toHaveBeenCalled();
  expect(api.sent.filter((request) => request.method === 'POST')).toEqual([]);
  expect(screen.getByLabelText('Steps')).toHaveValue('Typed and not saved.');
});

test('Open Lookups asks before it drops typed text', async () => {
  desk({ items: [procedure()] });
  const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false);
  const { onOpenLookups } = mount();
  await open('Refund request');
  type('Typed and not saved.');
  fireEvent.click(await screen.findByRole('button', { name: m.openLookups }));
  expect(confirm).toHaveBeenCalled();
  expect(onOpenLookups).not.toHaveBeenCalled();
});

test('the editor refuses one more live procedure than there can be', async () => {
  desk({ items: [procedure({ live_version: 1 }), second()], liveLimit: 1 });
  mount();
  await open('Late delivery');
  press('Make live');
  expect(screen.getByText(m.liveFull(1))).toBeInTheDocument();
  expect(screen.queryByRole('alertdialog')).toBeNull();
});

test('a version is called untried when only an older one was tried', async () => {
  desk({ items: [procedure({ version: 2, last_replay: { run_id: pid(9), version: 1, at, used_for: 20, scored: 20 } })] });
  mount();
  fireEvent.click(await screen.findByRole('button', { name: 'Make Refund request live' }));
  expect(within(dialog()).getByText(m.factUntried(2))).toBeInTheDocument();
});

test('Lookups and Auto are only said for the first procedure that goes live', async () => {
  desk({ items: [procedure({ live_version: 1 }), second()], servers: [lookupServer()] });
  mount(draftsOn('auto'));
  await screen.findByRole('button', { name: 'Make Late delivery live' });
  await settle();
  press('Make Late delivery live');
  expect(within(dialog()).queryByText(m.factLookups)).toBeNull();
  expect(within(dialog()).queryByText(m.factAuto)).toBeNull();
});

test('nothing is said about Auto while reply drafts are off', async () => {
  desk({ items: [procedure()] });
  const on = draftsOn('auto');
  mount({ ...on, slots: on.slots.map((slot) => (slot.slot === 'draft' ? { ...slot, enabled: false } : slot)) });
  fireEvent.click(await screen.findByRole('button', { name: 'Make Refund request live' }));
  expect(within(dialog()).queryByText(m.factAuto)).toBeNull();
});

test('lookups coming back is only said when the last live procedure goes off', async () => {
  desk({ items: [procedure({ live_version: 1 }), second({ live_version: 1 })], servers: [lookupServer()] });
  mount();
  await screen.findByRole('button', { name: 'Open Refund request' });
  await settle();
  const turnOff = async (name: string) => {
    press(new RegExp(`Actions for ${name}`));
    fireEvent.click(screen.getByRole('menuitem', { name: m.turnOff }));
    await screen.findByText(m.turnedOff);
  };
  await turnOff('Refund request');
  expect(screen.queryByText(new RegExp(m.lastLiveGone))).toBeNull();
  await turnOff('Late delivery');
  await waitFor(() => expect(screen.getByText(new RegExp(m.lastLiveGone))).toBeInTheDocument());
});

test('the note about a newer version is not read out as a result', async () => {
  desk({ items: [procedure({ version: 2, live_version: 1 })] });
  mount();
  const note = await screen.findByText(m.newer(2));
  expect(note.closest('[role="status"]')).toBeNull();
});

test('an open trash reads itself again after a move to the trash', async () => {
  desk({ items: [procedure()] });
  mount();
  press(await screen.findByRole('button', { name: m.trashLink }).then(() => m.trashLink));
  await screen.findByText(m.trashEmpty);
  press(/Actions for Refund request/);
  fireEvent.click(screen.getByRole('menuitem', { name: m.trash }));
  await waitFor(() => expect(screen.queryByText(m.trashEmpty)).toBeNull());
  expect(await screen.findByRole('button', { name: /^Restore/ })).toBeInTheDocument();
});

test('a save refused because the session ended says so, so the text is copied first', async () => {
  desk({ items: [procedure()], answer: (s) => (s.method === 'PATCH' ? new Response('{}', { status: 401 }) : undefined) });
  mount();
  await open('Refund request');
  type('Typed and not saved.');
  press('Save');
  expect(await screen.findByText(m.signedOut)).toBeInTheDocument();
  expect(screen.getByLabelText('Steps')).toHaveValue('Typed and not saved.');
});

test('after Save the result takes the focus the button lost', async () => {
  desk({ items: [procedure()] });
  mount();
  await open('Refund request');
  type('New steps.');
  const save = screen.getByRole('button', { name: 'Save' });
  save.focus();
  fireEvent.click(save);
  await waitFor(() => expect(screen.getByText(m.savedNotLive)).toHaveFocus());
});

// Someone else moved it to the trash and the list was not read again yet: the server answers 404.
const goneOnSave = () => {
  const api = desk({ items: [procedure()], answer: (s) => {
    if (s.method !== 'PATCH') return undefined;
    api.state.items = [];
    return new Response('{}', { status: 404 });
  } });
};

test('a save answered "not found" reads the list again and says who moved it, keeping the text', async () => {
  goneOnSave();
  mount();
  await open('Refund request');
  type('Typed and not saved.');
  press('Save');
  expect(await screen.findByText(m.deletedElsewhere)).toBeInTheDocument();
  expect(screen.getByLabelText('Steps')).toHaveValue('Typed and not saved.');
});

test('Make live answered "not found" closes its dialog and says the same', async () => {
  goneOnSave();
  mount();
  await open('Refund request');
  type('Typed and not saved.');
  press('Save and make live');
  fireEvent.click(within(dialog()).getByRole('button', { name: 'Make live' }));
  expect(await screen.findByText(m.deletedElsewhere)).toBeInTheDocument();
  expect(screen.queryByRole('alertdialog')).toBeNull();
  expect(screen.getByLabelText('Steps')).toHaveValue('Typed and not saved.');
});

test('Make live from a row that is gone closes its dialog and says so', async () => {
  goneOnSave();
  mount();
  fireEvent.click(await screen.findByRole('button', { name: 'Make Refund request live' }));
  fireEvent.click(within(dialog()).getByRole('button', { name: 'Make live' }));
  expect(await screen.findByText(m.gone)).toBeInTheDocument();
  expect(screen.queryByRole('alertdialog')).toBeNull();
});

test('with typed text the dialog names the version that typing will become', async () => {
  desk({ items: [procedure({ version: 2, live_version: 2 })] });
  mount();
  await open('Refund request');
  type('Typed and not saved.');
  press('Save and make live');
  expect(dialog()).toHaveAccessibleName(m.liveAgainTitle(3, 'Refund request'));
  expect(within(dialog()).getByText(m.factUntried(3))).toBeInTheDocument();
});

// A try that says nothing about the procedure is no reason to stop warning.
const replay = (used_for: number, scored: number) => procedure({ last_replay: { run_id: pid(9), version: 1, at, used_for, scored } });
const askLive = async () => fireEvent.click(await screen.findByRole('button', { name: 'Make Refund request live' }));

test('a try where no conversation used it says so, and Make live warns without calling it untried', async () => {
  desk({ items: [replay(0, 0)] });
  mount();
  expect((await screen.findByText(/Tried version 1 on/)).textContent).toContain(m.triedNone);
  await askLive();
  expect(within(dialog()).getByText(m.factUnused(1))).toBeInTheDocument();
  expect(within(dialog()).queryByText(m.factUntried(1))).toBeNull();
  expect(within(dialog()).getByRole('button', { name: m.tryFirst })).toBeInTheDocument();
});

test('a try with fewer than 10 scored says it is too few to judge, and Make live warns', async () => {
  desk({ items: [replay(12, 9)] });
  mount();
  expect((await screen.findByText(/Tried version 1 on/)).textContent).toContain(m.triedFew);
  await askLive();
  expect(within(dialog()).getByText(m.factFew(1))).toBeInTheDocument();
  expect(within(dialog()).queryByText(m.factUntried(1))).toBeNull();
  expect(within(dialog()).getByRole('button', { name: m.tryFirst })).toBeInTheDocument();
});

test('a try with 10 scored needs no warning', async () => {
  desk({ items: [replay(10, 10)] });
  mount();
  const line = (await screen.findByText(/Tried version 1 on/)).textContent;
  expect(line).not.toContain(m.triedFew);
  expect(line).not.toContain(m.triedNone);
  await askLive();
  expect(within(dialog()).queryByText(m.factFew(1))).toBeNull();
  expect(within(dialog()).queryByText(m.factUntried(1))).toBeNull();
  expect(within(dialog()).queryByRole('button', { name: m.tryFirst })).toBeNull();
});

test('turning a procedure on or off reads the History tab again', async () => {
  desk({ items: [procedure({ live_version: 1 })] });
  const { client } = mount();
  await screen.findByRole('button', { name: 'Open Refund request' });
  client.setQueryData(['ai-settings'], {});
  press(/Actions for Refund request/);
  fireEvent.click(screen.getByRole('menuitem', { name: m.turnOff }));
  await screen.findByText(m.turnedOff);
  await waitFor(() => expect(client.getQueryState(['ai-settings'])?.isInvalidated).toBe(true));
});
