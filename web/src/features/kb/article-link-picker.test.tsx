import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { ArticleLinkPicker } from './article-link-picker';
import { article, json, linked, refusal, serve, summary } from './kb.test.fixture';

afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks(); });

const center = (enabled: boolean) => ({ enabled, title: '', locale: 'en', require_approval: false, content_version: 3, updated_at: null, show_tags: false, show_author: false, request_form: false, request_suggestions: true, feedback_conversations: false, url: 'https://desk.example.com/help/acme' });
const reset = linked(summary(7, 'Reset your password', 'published'));
const refund = linked(summary(8, 'Refund steps', 'published'));

function open(props: Partial<Parameters<typeof ArticleLinkPicker>[0]> = {}, client = new QueryClient({ defaultOptions: { queries: { retry: false } } })) {
  const onInsert = vi.fn();
  const box = { current: null as HTMLTextAreaElement | null };
  render(<QueryClientProvider client={client}>
    <textarea ref={box} aria-label="Message body" />
    <ArticleLinkPicker box={box} onInsert={onInsert} onClose={vi.fn()} {...props} />
  </QueryClientProvider>);
  return onInsert;
}

test('lists only published articles, searches them on the server, and Enter picks one with its public address', async () => {
  const calls = serve({
    'GET /api/v1/help-center': () => json(200, center(true)),
    'GET /api/v1/kb/articles': (call) => json(200, { items: call.search.get('q') === 'refund' ? [refund] : [reset, refund], next_cursor: null }),
  });
  const onPick = open();
  expect(screen.getByRole('dialog', { name: 'Articles' })).toBeInTheDocument();
  expect(await screen.findByRole('option', { name: 'Reset your password', selected: true })).toBeInTheDocument();
  const search = screen.getByRole('combobox', { name: 'Search published articles' });
  expect(search).toHaveFocus();
  fireEvent.change(search, { target: { value: 'refund' } });
  await waitFor(() => expect(screen.getAllByRole('option').map((option) => option.firstElementChild?.textContent)).toEqual(['Refund steps']));
  expect(screen.getByRole('option', { name: 'Refund steps' })).toHaveAccessibleDescription('desk.example.com/help/acme/a/8-refund-steps');
  fireEvent.keyDown(search, { key: 'Enter' });
  expect(onPick).toHaveBeenCalledExactlyOnceWith('Refund steps\nhttps://desk.example.com/help/acme/a/8-refund-steps');
  const lists = calls.filter((call) => call.path === '/api/v1/kb/articles');
  // Without a search they come in the help center's order, the one the team set by hand.
  expect(lists.every((call) => call.search.get('status') === 'published' && call.search.get('sort') === 'manual')).toBe(true);
  expect(lists.map((call) => call.search.get('q'))).toEqual([null, 'refund']);
});

test('while the help center is off it says why there is nothing to link, and an admin gets the way to Settings', async () => {
  // The list is asked for beside the help center; while it is off its articles are not offered.
  serve({ 'GET /api/v1/help-center': () => json(200, center(false)), 'GET /api/v1/kb/articles': () => json(200, { items: [reset], next_cursor: null }) });
  const opened = vi.spyOn(window, 'open').mockReturnValue(null);
  open({ canManage: true });
  expect(await screen.findByText(/The help center is off, so no article has a public page to link to\./)).toHaveAttribute('role', 'status');
  fireEvent.click(screen.getByRole('button', { name: 'Open help center settings' }));
  // A new tab, so the draft in the reply box stays.
  expect(opened).toHaveBeenCalledExactlyOnceWith('/knowledge/settings#help-center-heading', '_blank', 'noopener');
  expect(screen.queryByRole('option')).not.toBeInTheDocument();
});

test('an agent is told who can turn it on', async () => {
  serve({ 'GET /api/v1/help-center': () => json(200, center(false)) });
  open();
  expect(await screen.findByText(/An admin can turn it on in Settings\./)).toHaveAttribute('role', 'status');
  expect(screen.queryByRole('button', { name: 'Open help center settings' })).not.toBeInTheDocument();
});

test('says when nothing is published yet', async () => {
  serve({ 'GET /api/v1/help-center': () => json(200, center(true)), 'GET /api/v1/kb/articles': () => json(200, { items: [], next_cursor: null }) });
  open();
  expect(await screen.findByText(/No article is published yet\./)).toHaveAttribute('role', 'status');
});

test('a refused list is a failure, never "nothing published"', async () => {
  serve({ 'GET /api/v1/help-center': () => json(200, center(true)), 'GET /api/v1/kb/articles': () => refusal(402, 'workspace_locked', 'Locked') });
  open();
  expect(await screen.findByRole('alert')).toHaveTextContent('Articles could not be loaded.');
  expect(screen.queryByText('No article is published yet.')).not.toBeInTheDocument();
});

test('opening it asks again: the help center turned on in another tab, or an article just published, shows up', async () => {
  serve({ 'GET /api/v1/help-center': () => json(200, center(true)), 'GET /api/v1/kb/articles': () => json(200, { items: [reset], next_cursor: null }) });
  // The app keeps answers for 15 seconds; what this page saw a moment ago was the help center off.
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 15_000 } } });
  client.setQueryData(['help-center'], center(false));
  open({}, client);
  expect(await screen.findByRole('option', { name: 'Reset your password' })).toBeInTheDocument();
});

test('Enter right after typing waits for the search and links what was searched, never the list from before', async () => {
  let asked = false;
  let answer: (value: Response) => void = () => {};
  serve({
    'GET /api/v1/help-center': () => json(200, center(true)),
    'GET /api/v1/kb/articles': (call) => (call.search.get('q') === 'refund' ? new Promise<Response>((resolve) => { asked = true; answer = resolve; }) : json(200, { items: [reset, refund], next_cursor: null })),
  });
  const onPick = open();
  await screen.findByRole('option', { name: 'Reset your password', selected: true });
  const search = screen.getByRole('combobox', { name: 'Search published articles' });
  fireEvent.change(search, { target: { value: 'refund' } });
  fireEvent.keyDown(search, { key: 'Enter' });
  expect(onPick).not.toHaveBeenCalled();
  await waitFor(() => expect(asked).toBe(true));
  expect(onPick).not.toHaveBeenCalled();
  answer(json(200, { items: [refund], next_cursor: null }));
  await waitFor(() => expect(onPick).toHaveBeenCalledExactlyOnceWith('Refund steps\nhttps://desk.example.com/help/acme/a/8-refund-steps'));
});

test('the list is asked for beside the help center, not after it', async () => {
  let answer: (value: Response) => void = () => {};
  const calls = serve({
    'GET /api/v1/help-center': () => new Promise<Response>((resolve) => { answer = resolve; }),
    'GET /api/v1/kb/articles': () => json(200, { items: [reset], next_cursor: null }),
  });
  open();
  await waitFor(() => expect(calls.map((call) => call.path)).toEqual(['/api/v1/help-center', '/api/v1/kb/articles']));
  expect(screen.queryByRole('option')).not.toBeInTheDocument();
  answer(json(200, center(true)));
  expect(await screen.findByRole('option', { name: 'Reset your password' })).toBeInTheDocument();
});

test('typing before the help center answered is still the search, and Enter links what it finds', async () => {
  let answer: (value: Response) => void = () => {};
  const calls = serve({
    'GET /api/v1/help-center': () => new Promise<Response>((resolve) => { answer = resolve; }),
    'GET /api/v1/kb/articles': (call) => json(200, { items: call.search.get('q') === 'refund' ? [refund] : [reset, refund], next_cursor: null }),
  });
  const onInsert = open();
  const search = screen.getByRole('combobox', { name: 'Search published articles' });
  fireEvent.change(search, { target: { value: 'refund' } });
  // Enter before anything answered waits for the search too.
  fireEvent.keyDown(search, { key: 'Enter' });
  expect(onInsert).not.toHaveBeenCalled();
  answer(json(200, center(true)));
  await waitFor(() => expect(calls.some((call) => call.path === '/api/v1/kb/articles' && call.search.get('q') === 'refund')).toBe(true));
  // The reply carries the address a reader gets, never the team's preview mark (team-link.ts).
  await waitFor(() => expect(onInsert).toHaveBeenCalledExactlyOnceWith('Refund steps\nhttps://desk.example.com/help/acme/a/8-refund-steps'));
  expect(screen.getAllByRole('option').map((option) => option.firstElementChild?.textContent)).toEqual(['Refund steps']);
  expect(onInsert).toHaveBeenCalledExactlyOnceWith('Refund steps\nhttps://desk.example.com/help/acme/a/8-refund-steps');
});

test('typing while it asks again about a help center it last saw off is still the search', async () => {
  let answer: (value: Response) => void = () => {};
  serve({
    'GET /api/v1/help-center': () => new Promise<Response>((resolve) => { answer = resolve; }),
    'GET /api/v1/kb/articles': (call) => json(200, { items: call.search.get('q') === 'refund' ? [refund] : [reset, refund], next_cursor: null }),
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 15_000 } } });
  client.setQueryData(['help-center'], center(false));
  open({}, client);
  // Not "off" yet: it is asking again.
  expect(screen.getByRole('status')).toHaveTextContent('Loading articles…');
  fireEvent.change(screen.getByRole('combobox', { name: 'Search published articles' }), { target: { value: 'refund' } });
  answer(json(200, center(true)));
  await waitFor(() => expect(screen.getAllByRole('option').map((option) => option.firstElementChild?.textContent)).toEqual(['Refund steps']));
});

test('Enter that commits an input method (Safari sends keyCode 229) while the search runs links nothing', async () => {
  serve({
    'GET /api/v1/help-center': () => json(200, center(true)),
    'GET /api/v1/kb/articles': (call) => json(200, { items: call.search.get('q') ? [refund] : [reset, refund], next_cursor: null }),
  });
  const onInsert = open();
  await screen.findByRole('option', { name: 'Reset your password' });
  const search = screen.getByRole('combobox', { name: 'Search published articles' });
  fireEvent.change(search, { target: { value: 'refu' } });
  fireEvent.keyDown(search, { key: 'Enter', keyCode: 229 });
  await waitFor(() => expect(screen.getAllByRole('option').map((option) => option.firstElementChild?.textContent)).toEqual(['Refund steps']));
  await new Promise((resolve) => setTimeout(resolve, 50));
  expect(onInsert).not.toHaveBeenCalled();
});

test('Enter while it asks again about a help center it last saw off waits, and links once it is on', async () => {
  let answer: (value: Response) => void = () => {};
  serve({
    'GET /api/v1/help-center': () => new Promise<Response>((resolve) => { answer = resolve; }),
    'GET /api/v1/kb/articles': () => json(200, { items: [reset], next_cursor: null }),
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 15_000 } } });
  client.setQueryData(['help-center'], center(false));
  client.setQueryData(['kb-articles', { q: undefined, status: 'published', for: 'reply' }], { items: [reset], next_cursor: null });
  const onInsert = open({}, client);
  fireEvent.keyDown(screen.getByRole('combobox', { name: 'Search published articles' }), { key: 'Enter' });
  expect(onInsert).not.toHaveBeenCalled();
  answer(json(200, center(true)));
  await waitFor(() => expect(onInsert).toHaveBeenCalledExactlyOnceWith('Reset your password\nhttps://desk.example.com/help/acme/a/7-reset-your-password'));
});

const hardware = '33333333-3333-4333-8333-333333333333';
const onHardware = 'https://help.hardware.example/a/7-reset-your-password';

test('a conversation that came through another help center links the article there, and says why one it does not show goes in as text', async () => {
  const calls = serve({
    // The primary is off: the other help center answers on a domain of its own.
    'GET /api/v1/help-center': () => json(200, center(false)),
    'GET /api/v1/kb/articles': () => json(200, { items: [linked(reset, null, onHardware), linked(refund, 'not_shown')], next_cursor: null }),
    [`GET /api/v1/kb/articles/${refund.id}`]: () => json(200, article({ ...refund, body_md: 'Send it back first.' })),
  });
  const onInsert = open({ helpCenter: { id: hardware, primary: false } });
  const option = await screen.findByRole('option', { name: 'Reset your password' });
  expect(option).toHaveAccessibleDescription('help.hardware.example/a/7-reset-your-password');
  expect(calls.find((call) => call.path === '/api/v1/kb/articles')?.search.get('link_help_center_id')).toBe(hardware);
  fireEvent.click(option);
  expect(onInsert).toHaveBeenLastCalledWith(`Reset your password\n${onHardware}`);
  const other = screen.getByRole('option', { name: 'Refund steps' });
  expect(other).toHaveAccessibleDescription('Inserts its text: not on this conversation’s help center.');
  fireEvent.click(other);
  await waitFor(() => expect(onInsert).toHaveBeenLastCalledWith('Send it back first.'));
});

test('while the help center of the conversation is off its articles go in as text, and the list says so', async () => {
  serve({ 'GET /api/v1/help-center': () => json(200, center(true)), 'GET /api/v1/kb/articles': () => json(200, { items: [linked(reset, 'help_center_off')], next_cursor: null }) });
  open({ helpCenter: { id: hardware, primary: false } });
  expect(await screen.findByRole('option', { name: 'Reset your password' })).toHaveAccessibleDescription('Inserts its text: this conversation’s help center is off.');
});

test.each([['without a help center', null], ['that came through the primary', { id: hardware, primary: true }]])('a conversation %s links on the primary one', async (_, helpCenter) => {
  const calls = serve({ 'GET /api/v1/help-center': () => json(200, center(true)), 'GET /api/v1/kb/articles': () => json(200, { items: [reset, linked(refund, 'not_shown')], next_cursor: null }) });
  open({ helpCenter });
  expect(await screen.findByRole('option', { name: 'Refund steps' })).toHaveAccessibleDescription('Inserts its text: not on this conversation’s help center.');
  expect(calls.find((call) => call.path === '/api/v1/kb/articles')?.search.get('link_help_center_id')).toBe('primary');
});
