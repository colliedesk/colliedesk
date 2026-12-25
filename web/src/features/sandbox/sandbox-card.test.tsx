import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { leaveTo } from '../../lib/leave-to';
import { navigation } from '../../lib/stale-build';
import { calls, fetchMock, openApp, sandbox, serve } from './sandbox-test-server';

vi.mock('../../lib/leave-to', () => ({ leaveTo: vi.fn() }));
vi.stubGlobal('fetch', fetchMock);
afterEach(() => { fetchMock.mockReset(); vi.mocked(leaveTo).mockReset(); });

const path = '/settings/ai?tab=external';
const card = async (heading = 'Sandbox') => within((await screen.findByRole('heading', { name: heading })).closest('section') as HTMLElement);

test('an admin creates the sandbox and is offered to open it', async () => {
  serve({ status: { sandbox: null } });
  openApp(path);
  const region = await card();
  fireEvent.click(await region.findByRole('button', { name: 'Create sandbox' }));
  const open = await region.findByRole('button', { name: 'Open sandbox' });
  await waitFor(() => expect(document.activeElement).toBe(open));
  expect(region.getByRole('status').textContent).toBe('Sandbox ready. Open it, then create a token there for your agent.');
  expect(region.getByText('12 conversations · Samples added Nov 13, 2026', { exact: false })).toBeTruthy();
  fireEvent.click(open);
  await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(sandbox.url));
});

test('Delete asks first, then leaves the card ready to create again', async () => {
  serve();
  openApp(path);
  const region = await card(sandbox.name);
  fireEvent.click(await region.findByRole('button', { name: 'Delete' }));
  const dialog = within(await screen.findByRole('alertdialog', { name: 'Delete the sandbox?' }));
  expect(dialog.getByText(/Beta Desk is not touched/)).toBeTruthy();
  expect(dialog.getByText(/Anyone in the sandbox is signed out of it\./)).toBeTruthy();
  expect(calls('/api/v1/sandbox', 'DELETE')).toHaveLength(0);
  fireEvent.click(dialog.getByRole('button', { name: 'Delete sandbox' }));
  const create = await screen.findByRole('button', { name: 'Create sandbox' });
  await waitFor(() => expect(document.activeElement).toBe(create));
  expect(screen.getByText('Sandbox deleted.')).toBeTruthy();
});

test('a person who may only open it has Open alone', async () => {
  serve({ role: 'agent' });
  openApp(path);
  const region = await card(sandbox.name);
  await region.findByRole('button', { name: 'Open sandbox' });
  expect(region.queryByRole('button', { name: 'Reset' })).toBeNull();
  expect(region.queryByRole('button', { name: 'Delete' })).toBeNull();
});

test('in the sandbox itself there is Reset and no Delete', async () => {
  serve({ inside: true });
  openApp(path);
  const region = await card('You are in the sandbox of Beta Desk');
  expect(region.getByText('Create a token below: it reaches only this sandbox.')).toBeTruthy();
  expect(region.queryByRole('button', { name: 'Delete' })).toBeNull();
  expect(region.queryByRole('button', { name: 'Open sandbox' })).toBeNull();
  fireEvent.click(region.getByRole('button', { name: 'Reset' }));
  const dialog = within(await screen.findByRole('alertdialog'));
  fireEvent.click(dialog.getByRole('button', { name: 'Reset sandbox' }));
  await waitFor(() => expect(region.getByRole('status').textContent).toBe('Sandbox reset: 12 sample conversations are back.'));
  expect(calls('/api/v1/sandbox/reset', 'POST')).toHaveLength(1);
});

test('samples that are not all there are said, with Reset first', async () => {
  serve({ status: { sandbox: { ...sandbox, seeded_at: null as never } } });
  openApp(path);
  const region = await card(sandbox.name);
  expect(region.getByText('The sample conversations are not all there. Reset to add them again.')).toBeTruthy();
  const names = region.getAllByRole('button').map((button) => button.textContent).filter((name) => name && name !== '?');
  expect(names.indexOf('Reset')).toBeLessThan(names.indexOf('Open sandbox'));
});

test('after Reset of samples that were not whole, the focus stays on Reset', async () => {
  serve({ status: { sandbox: { ...sandbox, seeded_at: null as never } } });
  openApp(path);
  const region = await card(sandbox.name);
  const reset = await region.findByRole('button', { name: 'Reset' });
  reset.focus();
  fireEvent.click(reset);
  fireEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Reset sandbox' }));
  await region.findByText(/Samples added/);
  await waitFor(() => expect(document.activeElement).toBe(region.getByRole('button', { name: 'Reset' })));
});

test('a sandbox deleted elsewhere leaves the card ready to create again', async () => {
  serve({ gone: true });
  openApp(path);
  const region = await card(sandbox.name);
  fireEvent.click(await region.findByRole('button', { name: 'Open sandbox' }));
  expect(await screen.findByRole('button', { name: 'Create sandbox' })).toBeTruthy();
  expect(screen.queryByText('The sandbox was not opened. Try again.')).toBeNull();
});

test('a card the browser brings back from memory loads again', async () => {
  const reload = vi.spyOn(navigation, 'reload').mockImplementation(() => {});
  serve();
  openApp(path);
  await card(sandbox.name);
  window.dispatchEvent(Object.assign(new Event('pageshow'), { persisted: true }));
  expect(reload).toHaveBeenCalledTimes(1);
});

test('a Reset of a sandbox deleted elsewhere does not ask again about the next one', async () => {
  serve({ gone: true });
  openApp(path);
  const region = await card(sandbox.name);
  fireEvent.click(await region.findByRole('button', { name: 'Reset' }));
  fireEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Reset sandbox' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Create sandbox' }));
  await screen.findByRole('button', { name: 'Open sandbox' });
  expect(screen.queryByRole('alertdialog')).toBeNull();
});
