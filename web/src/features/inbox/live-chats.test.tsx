import { QueryClient, QueryClientProvider, QueryObserver } from '@tanstack/react-query';
import { act, renderHook } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, beforeAll, beforeEach, expect, test, vi } from 'vitest';
import { useInboxActivity } from './use-inbox-activity';
import { useLiveChat } from './live-chat-store';

// The app's wait for live chats (#124), through the hook the shell runs: it loads only while a help chat channel
// answers live, holds one wait per tab, backs off after a failure, stops at sign-out, and adds a visitor's line
// to the open timeline without fetching it again.

const me = '66666666-6666-4666-8666-666666666666';
const conversation = '11111111-1111-4111-8111-111111111111';
const api = vi.hoisted(() => ({ inboxActivity: vi.fn() }));
vi.mock('../../api/client', () => ({ api, UnauthorizedError: class extends Error {}, WorkspaceLockedError: class extends Error {} }));

const notifications: Array<{ title: string; options?: NotificationOptions }> = [];
const shown: FakeNotification[] = [];
class FakeNotification {
  static permission: NotificationPermission = 'granted';
  onclick: (() => void) | null = null;
  constructor(title: string, options?: NotificationOptions) { notifications.push({ title, options }); shown.push(this); }
}

const activity = (live: boolean) => ({ now: '2026-11-29T10:00:00Z', new_conversations: [], assigned_to_me: [], updated: [], viewing: [], live_chat: live });
const line = (id: string, body: string, at: string) => ({
  id, conversation_id: conversation, author_agent_id: null, author_name: 'Ana Nguyen', agent_token: null, agent_request_id: null, ai_draft_id: null,
  ai_draft_outcome: null, ai_draft_source: null, drafted_by: null, kind: 'incoming', body, body_html: null, origin: null, attachments: [], cc: [],
  created_at: at, delivery: null, email: null, reply_number: null, channel_meta: { live: true },
});
const chat = (state: 'waiting' | 'live', lines: ReturnType<typeof line>[] = []) => ({
  conversation_id: conversation, number: 42, subject: 'The reset link expired', channel_id: '22222222-2222-4222-8222-222222222222',
  contact: { id: '33333333-3333-4333-8333-333333333333', name: 'Ana Nguyen', email: null }, state, requested_at: '2026-11-29T10:00:05Z',
  waiting_since: state === 'waiting' ? '2026-11-29T10:00:05Z' : null, answered_by: null, answered_at: null, ended_at: null,
  visitor: { here: true, typing: false, seen_at: null }, latest_reply_number: 0, lines,
});
const list = (now: string, chats: ReturnType<typeof chat>[] = []) => ({ now, live_on: true, chats });

// Each wait is a request the test answers when it chooses, as the server does at a change.
type Pending = { url: URL; resolve: (response: Response) => void; reject: (error: unknown) => void; signal?: AbortSignal };
let waits: Pending[] = [];
const fetchMock = vi.fn((input: string, init?: RequestInit) => new Promise<Response>((resolve, reject) => {
  const pending = { url: new URL(input, 'https://desk.example'), resolve, reject, signal: init?.signal ?? undefined };
  init?.signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')));
  waits.push(pending);
}));
const answer = async (body: unknown, status = 200, headers: Record<string, string> = {}) => {
  const next = waits.shift();
  if (!next) throw new Error('no wait is held');
  next.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json', ...headers } }));
  await tick(0);
};

let client: QueryClient;
const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
const tick = (ms: number) => act(async () => { await vi.advanceTimersByTimeAsync(ms); await vi.advanceTimersByTimeAsync(1); });
const liveCalls = () => fetchMock.mock.calls.filter(([url]) => String(url).startsWith('/api/v1/live-chats'));

beforeEach(() => {
  vi.useFakeTimers();
  waits = [];
  notifications.length = 0;
  shown.length = 0;
  document.title = 'Inbox';
  localStorage.setItem('colliedesk.desktop-notifications', 'on');
  vi.stubGlobal('Notification', FakeNotification);
  vi.stubGlobal('fetch', fetchMock);
  vi.spyOn(document, 'hasFocus').mockReturnValue(false);
  vi.spyOn(Math, 'random').mockReturnValue(0);
  fetchMock.mockClear();
  api.inboxActivity.mockReset();
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
});
// The chunk is imported for real; loading it once up front lets the hook's import settle within a tick.
beforeAll(async () => { await import('./live-chats'); });
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals(); vi.restoreAllMocks(); localStorage.clear(); });

const settle = async () => { for (let i = 0; i < 20 && waits.length === 0; i++) await tick(10); };

test('nothing loads while no help chat is live', async () => {
  api.inboxActivity.mockResolvedValue(activity(false));
  renderHook(() => useInboxActivity(true, me), { wrapper });
  await tick(0);
  await tick(100);
  expect(liveCalls()).toHaveLength(0);
});

test('holds one wait per tab and re-issues it after each answer', async () => {
  api.inboxActivity.mockResolvedValue(activity(true));
  renderHook(() => useInboxActivity(true, me), { wrapper });
  await settle();
  // The first ask answers at once, so the marks show; each later one waits for a change.
  expect(waits).toHaveLength(1);
  expect(waits[0].url.searchParams.get('wait')).toBe('0');
  expect(waits[0].url.searchParams.get('client_id')).toBeTruthy();
  await answer(list('2026-11-29T10:00:00Z'));
  expect(waits).toHaveLength(1);
  expect(waits[0].url.searchParams.get('wait')).toBe('25');
  expect(waits[0].url.searchParams.get('cursor')).toBe('2026-11-29T10:00:00Z');
  await answer(list('2026-11-29T10:00:25Z'));
  expect(waits).toHaveLength(1);
  expect(waits[0].url.searchParams.get('cursor')).toBe('2026-11-29T10:00:25Z');
  // The next activity poll changes nothing: still one wait.
  await tick(20_000);
  expect(waits).toHaveLength(1);
  expect(liveCalls()).toHaveLength(3);
});

test('backs off after an error and stops on sign-out', async () => {
  api.inboxActivity.mockResolvedValue(activity(true));
  const { rerender } = renderHook(({ enabled }) => useInboxActivity(enabled, me), { wrapper, initialProps: { enabled: true } });
  await settle();
  await answer({}, 500);
  expect(waits).toHaveLength(0);
  await tick(990);
  expect(waits).toHaveLength(0);
  await tick(20);
  expect(waits).toHaveLength(1);
  // A second failure waits longer, and a busy server's Retry-After is kept.
  await answer({}, 503, { 'Retry-After': '7' });
  await tick(6_900);
  expect(waits).toHaveLength(0);
  await tick(200);
  expect(waits).toHaveLength(1);
  const held = waits[0];
  rerender({ enabled: false });
  await tick(0);
  expect(held.signal?.aborted).toBe(true);
  await tick(60_000);
  expect(liveCalls()).toHaveLength(3);
});

test('adds a visitor line to the open timeline without refetching', async () => {
  api.inboxActivity.mockResolvedValue(activity(true));
  const first = line('44444444-4444-4444-8444-444444444441', 'The reset link expired', '2026-11-29T10:00:05Z');
  const fetchTimeline = vi.fn().mockResolvedValue({ items: [first] });
  client.setQueryData(['messages', conversation], { items: [first] });
  const timeline = new QueryObserver(client, { queryKey: ['messages', conversation], queryFn: fetchTimeline, staleTime: Infinity });
  const unsubscribe = timeline.subscribe(() => {});
  renderHook(() => useInboxActivity(true, me), { wrapper });
  await settle();
  await answer(list('2026-11-29T10:00:06Z', [chat('waiting', [first])]));
  const second = line('44444444-4444-4444-8444-444444444442', 'Can someone send a new one?', '2026-11-29T10:00:30Z');
  await answer(list('2026-11-29T10:00:31Z', [chat('waiting', [first, second])]));
  const items = client.getQueryData<{ items: { id: string }[] }>(['messages', conversation])!.items;
  expect(items.map((item) => item.id)).toEqual([first.id, second.id]);
  expect(fetchTimeline).not.toHaveBeenCalled();
  unsubscribe();
});

test('a new waiting chat notifies once when notifications are on, and opens the conversation when pressed', async () => {
  api.inboxActivity.mockResolvedValue(activity(true));
  const open = vi.fn();
  const { result } = renderHook(() => { useInboxActivity(true, me, open); return useLiveChat(conversation); }, { wrapper });
  await settle();
  await answer(list('2026-11-29T10:00:00Z'));
  const question = line('44444444-4444-4444-8444-444444444441', 'The reset link expired', '2026-11-29T10:00:05Z');
  await answer(list('2026-11-29T10:00:06Z', [chat('waiting', [question])]));
  await answer(list('2026-11-29T10:00:07Z', [chat('waiting')]));
  expect(notifications).toEqual([{ title: 'Ana Nguyen is waiting in the live chat', options: { body: 'The reset link expired', tag: conversation } }]);
  expect(document.title).toBe('(1) Inbox');
  expect(result.current?.state).toBe('waiting');
  shown[0].onclick?.();
  expect(open).toHaveBeenCalledWith(conversation);
});

test('nothing is notified when they are off', async () => {
  localStorage.setItem('colliedesk.desktop-notifications', 'off');
  api.inboxActivity.mockResolvedValue(activity(true));
  renderHook(() => useInboxActivity(true, me), { wrapper });
  await settle();
  await answer(list('2026-11-29T10:00:00Z'));
  await answer(list('2026-11-29T10:00:06Z', [chat('waiting')]));
  expect(notifications).toEqual([]);
  // The title still counts it: the tab is in the background.
  expect(document.title).toBe('(1) Inbox');
});

test('a visitor who leaves, comes back or ends the chat has the open conversation read again: a trial takes a reply only into the chat', async () => {
  api.inboxActivity.mockResolvedValue(activity(true));
  const read = vi.fn(async () => ({ id: conversation }));
  const watching = new QueryObserver(client, { queryKey: ['conversations', 'one', conversation], queryFn: read, staleTime: Infinity }).subscribe(() => undefined);
  const { unmount } = renderHook(() => useInboxActivity(true, me), { wrapper });
  await tick(0);
  const visitor = (here: boolean) => ({ ...chat('live'), visitor: { here, typing: false, seen_at: null } });
  await answer(list('2026-11-29T10:00:10Z', [visitor(true)]));
  const before = read.mock.calls.length;
  await answer(list('2026-11-29T10:00:11Z', [visitor(true)]));
  expect(read).toHaveBeenCalledTimes(before);
  await answer(list('2026-11-29T10:00:12Z', [visitor(false)]));
  expect(read).toHaveBeenCalledTimes(before + 1);
  await answer(list('2026-11-29T10:00:13Z', [visitor(true)]));
  expect(read).toHaveBeenCalledTimes(before + 2);
  await answer(list('2026-11-29T10:00:14Z', []));
  expect(read).toHaveBeenCalledTimes(before + 3);
  watching();
  unmount();
});
