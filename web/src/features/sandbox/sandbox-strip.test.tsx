import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { leaveTo } from '../../lib/leave-to';
import { navigation } from '../../lib/stale-build';
import { calls, fetchMock, openApp, parent, serve } from './sandbox-test-server';

vi.mock('../../lib/leave-to', () => ({ leaveTo: vi.fn() }));
vi.stubGlobal('fetch', fetchMock);
afterEach(() => { fetchMock.mockReset(); vi.mocked(leaveTo).mockReset(); vi.restoreAllMocks(); });

const strip = async () => screen.findByRole('region', { name: 'Sandbox' });

test('a sandbox says on every page that nothing is sent, and leads back', async () => {
  serve({ inside: true });
  openApp('/settings/account');
  const region = within(await strip());
  expect(region.getByText(': replies look sent and reach nobody.')).toBeTruthy();
  expect((await region.findByRole('link', { name: 'Connect an agent' })).getAttribute('href')).toBe('/settings/ai?tab=external');
  fireEvent.click(await region.findByRole('button', { name: 'Back to Beta Desk' }));
  await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(parent.url));
  expect(calls('/api/v1/sandbox/open', 'POST')).toHaveLength(1);
});

test('Connect an agent leaves once a token exists', async () => {
  serve({ inside: true, tokens: true });
  openApp('/settings/account');
  const region = within(await strip());
  await region.findByRole('button', { name: 'Back to Beta Desk' });
  // The list of sessions is read and shown from: the link is gone because of the token, not for want of the list.
  await waitFor(() => expect(calls('/api/v1/auth/sessions').length).toBeGreaterThan(0));
  await new Promise((done) => setTimeout(done, 50));
  expect(region.queryByRole('link', { name: 'Connect an agent' })).toBeNull();
});

test('a person who may not open it has the words alone', async () => {
  serve({ inside: true, role: 'agent', status: { parent: null, can_return: false } });
  openApp('/settings/account');
  const region = within(await strip());
  expect(region.queryByRole('button', { name: 'Reset' })).toBeNull();
  expect(region.queryByRole('button', { name: /^Back/ })).toBeNull();
});

// No way back only ever happens where both are on one address: a link there would open the sandbox again.
test('a browser with no way back signs out of the sandbox to sign in', async () => {
  const own = { name: 'Beta Desk', url: `${window.location.origin}/` };
  serve({ inside: true, openRefused: 'no_way_back', status: { parent: own } });
  openApp('/settings/account');
  const region = within(await strip());
  fireEvent.click(await region.findByRole('button', { name: 'Back to Beta Desk' }));
  const signIn = await region.findByRole('button', { name: 'Sign in to Beta Desk' });
  expect(region.queryByRole('button', { name: /^Back/ })).toBeNull();
  await waitFor(() => expect(document.activeElement).toBe(signIn));
  expect(leaveTo).not.toHaveBeenCalled();
  fireEvent.click(signIn);
  await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(own.url));
  expect(calls('/api/v1/auth/logout', 'POST')).toHaveLength(1);
});

test('a workspace that did not open says so and keeps Back', async () => {
  serve({ inside: true, openRefused: 'internal' });
  openApp('/settings/account');
  const region = within(await strip());
  fireEvent.click(await region.findByRole('button', { name: 'Back to Beta Desk' }));
  expect((await region.findByRole('alert')).textContent).toBe('Beta Desk did not open. Try again.');
  expect(region.getByRole('button', { name: 'Back to Beta Desk' })).toBeTruthy();
});

test('Reset from the strip opens the inbox and says what came back', async () => {
  serve({ inside: true });
  const router = openApp('/settings/account');
  const region = within(await strip());
  const reset = await region.findByRole('button', { name: 'Reset' });
  // A browser focuses the button a press lands on; jsdom does not.
  reset.focus();
  fireEvent.click(reset);
  const dialog = within(await screen.findByRole('alertdialog', { name: 'Reset the sandbox?' }));
  expect(dialog.getByText(/Every conversation, customer/)).toBeTruthy();
  fireEvent.click(dialog.getByRole('button', { name: 'Reset sandbox' }));
  await waitFor(() => expect(region.getByRole('status').textContent).toBe('Sandbox reset: 12 sample conversations are back.'));
  expect(router.state.location.pathname).toBe('/');
  expect(screen.queryByRole('alertdialog')).toBeNull();
  await waitFor(() => expect(document.activeElement).toBe(region.getByRole('button', { name: 'Reset' })));
  // The next page no longer says it.
  await router.navigate({ to: '/settings/account' });
  await waitFor(() => expect(region.getByRole('status').textContent).toBe(''));
});

test('a reset that failed is said in the dialog, which stays', async () => {
  serve({ inside: true, resetFails: true });
  openApp('/settings/account');
  fireEvent.click(await within(await strip()).findByRole('button', { name: 'Reset' }));
  const dialog = within(await screen.findByRole('alertdialog'));
  fireEvent.click(dialog.getByRole('button', { name: 'Reset sandbox' }));
  expect((await dialog.findByRole('alert')).textContent).toBe('The sandbox was not reset. Try again.');
});

test('a real workspace has no strip', async () => {
  serve();
  openApp('/settings/account');
  await screen.findByRole('heading', { name: 'Account' });
  expect(screen.queryByRole('region', { name: 'Sandbox' })).toBeNull();
});

test('pages a sandbox closes say where it is done instead, with the link on another host', async () => {
  serve({ inside: true });
  openApp('/settings/data');
  const link = await screen.findByRole('link', { name: 'Import in Beta Desk' });
  expect(link.getAttribute('href')).toBe('https://beta-desk.example.com/settings/data');
  expect(screen.getByText('A sandbox cannot import.', { exact: false })).toBeTruthy();
});

test('on one address the note names the workspace without a link to itself', async () => {
  serve({ inside: true, status: { parent: { name: 'Beta Desk', url: `${window.location.origin}/` } } });
  openApp('/settings/data');
  await waitFor(() => expect(document.querySelector('.sandbox-note')?.textContent).toBe('A sandbox cannot import. Import in Beta Desk.'));
  expect(screen.queryByRole('link', { name: 'Import in Beta Desk' })).toBeNull();
});

test('a request from a tab whose session moved is refused, not repeated, and the page loads again once', async () => {
  const reload = vi.spyOn(navigation, 'reload').mockImplementation(() => {});
  const server = serve({ inside: true });
  openApp('/settings/account');
  fireEvent.click(await within(await strip()).findByRole('button', { name: 'Reset' }));
  const dialog = within(await screen.findByRole('alertdialog'));
  server.switchWorkspace();
  fireEvent.click(dialog.getByRole('button', { name: 'Reset sandbox' }));
  await waitFor(() => expect(reload).toHaveBeenCalledTimes(1));
  expect(calls('/api/v1/sandbox/reset', 'POST')).toHaveLength(1);
  expect((calls('/api/v1/sandbox/reset', 'POST')[0][1] as RequestInit).headers).toMatchObject({ 'X-Workspace-Id': '22222222-2222-4222-8222-222222222222' });
  await new Promise((done) => setTimeout(done, 50));
  expect(calls('/api/v1/sandbox/reset', 'POST')).toHaveLength(1);
  expect(reload).toHaveBeenCalledTimes(1);
});

test('a page the browser brings back from memory loads again', async () => {
  const reload = vi.spyOn(navigation, 'reload').mockImplementation(() => {});
  serve({ inside: true });
  openApp('/settings/account');
  await strip();
  const shown = (persisted: boolean) => window.dispatchEvent(Object.assign(new Event('pageshow'), { persisted }));
  shown(false);
  expect(reload).not.toHaveBeenCalled();
  shown(true);
  expect(reload).toHaveBeenCalledTimes(1);
});

test('Reset asks about unsaved changes before anything is deleted', async () => {
  serve({ inside: true });
  const router = openApp('/settings/general');
  const region = within(await strip());
  fireEvent.change(await screen.findByRole('textbox', { name: 'Workspace name' }), { target: { value: 'Renamed' } });
  const asked = vi.spyOn(window, 'confirm').mockReturnValue(false);
  fireEvent.click(await region.findByRole('button', { name: 'Reset' }));
  const dialog = within(await screen.findByRole('alertdialog'));
  fireEvent.click(dialog.getByRole('button', { name: 'Reset sandbox' }));
  await waitFor(() => expect(asked).toHaveBeenCalled());
  expect(router.state.location.pathname).toBe('/settings/general');
  expect(calls('/api/v1/sandbox/reset', 'POST')).toHaveLength(0);
  fireEvent.click(dialog.getByRole('button', { name: 'Cancel' }));
  expect(screen.queryByRole('alertdialog')).toBeNull();
  // Leaving after all resets nothing that was not asked for again.
  asked.mockReturnValue(true);
  await router.navigate({ to: '/' });
  expect(calls('/api/v1/sandbox/reset', 'POST')).toHaveLength(0);
});

test('a revoked token brings Connect an agent back', async () => {
  serve({ inside: true, revoked: true });
  openApp('/settings/account');
  expect(await within(await strip()).findByRole('link', { name: 'Connect an agent' })).toBeTruthy();
});

test('setup is not offered in a sandbox', async () => {
  serve({ inside: true });
  const router = openApp('/setup');
  await waitFor(() => expect(router.state.location.pathname).toBe('/'));
});
