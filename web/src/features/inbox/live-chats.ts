import { z } from 'zod';
import type { QueryClient } from '@tanstack/react-query';
import { messageSchema } from '../../api/schemas';
import type { Generated, Message } from '../../api/schemas';
import { presenceClientId } from './presence-runtime';
import { setLiveChats } from './live-chat-store';
import { sessionFetch } from '../../api/session-fetch';

// The live chats of the workspace's help chat (#124): one wait held per tab while a help chat channel answers
// live, in its own chunk (live-chats-part.ts), loaded only once the activity poll says one does. Each answer
// replaces the live chats the screens read (live-chat-store.ts: the inbox list's marks, the open conversation's line), adds the
// visitor's new lines to an open timeline without fetching it again, and hands the chats that started waiting
// to the caller, which tells the person (a notification, the count in the title).

const liveChatSchema = z.object({
  conversation_id: z.string().uuid(), number: z.number().int(), subject: z.string(), channel_id: z.string().uuid(),
  contact: z.object({ id: z.string().uuid(), name: z.string(), email: z.string().nullable() }),
  state: z.enum(['waiting', 'live', 'email', 'ended']), requested_at: z.string().datetime(), waiting_since: z.string().datetime().nullable(),
  answered_by: z.object({ id: z.string().uuid(), name: z.string() }).nullable(), answered_at: z.string().datetime().nullable(), ended_at: z.string().datetime().nullable(),
  visitor: z.object({ here: z.boolean(), typing: z.boolean(), seen_at: z.string().datetime().nullable() }),
  latest_reply_number: z.number().int(), lines: z.array(messageSchema),
}) satisfies z.ZodType<Generated<'LiveChat'>>;
const liveChatListSchema = z.object({ now: z.string().datetime(), live_on: z.boolean(), chats: z.array(liveChatSchema) }) satisfies z.ZodType<Generated<'LiveChatList'>>;

export type LiveChatList = z.infer<typeof liveChatListSchema>;
export type LiveChat = LiveChatList['chats'][number];

// The server holds a wait at most this long; the browser gives up a little later.
const waitSeconds = 25;
const giveUpAfter = (waitSeconds + 10) * 1_000;
// After a failure the next try waits 1 s, doubling to 30 s, each with up to half of it at random, so tabs that
// lost the server together do not come back together.
const firstPause = 1_000;
const longestPause = 30_000;
// What a notification quotes of the visitor's first line.
const quoteLength = 120;

export interface WaitingChat { id: string; contact: string; text: string }

class Busy extends Error {
  constructor(readonly seconds: number) { super('busy'); }
}
class SignedOut extends Error {}

async function fetchLiveChats(cursor: string | undefined, wait: number, signal: AbortSignal): Promise<LiveChatList> {
  const query = new URLSearchParams({ wait: String(wait), client_id: presenceClientId });
  if (cursor) query.set('cursor', cursor);
  const response = await sessionFetch(`/api/v1/live-chats?${query}`, { signal });
  if (response.status === 401 || response.status === 403) throw new SignedOut();
  if (response.status === 503 || response.status === 429) throw new Busy(Number(response.headers.get('Retry-After')) || 0);
  if (!response.ok) throw new Error(`API ${response.status}`);
  return liveChatListSchema.parse(await response.json());
}

// mergeLines adds the visitor's lines a timeline on screen does not have yet, in order; a line already there
// (the lookback repeats them) is kept once.
function mergeLines(client: QueryClient, chat: LiveChat) {
  if (chat.lines.length === 0) return;
  client.setQueryData<{ items: Message[] }>(['messages', chat.conversation_id], (current) => {
    if (!current) return current;
    const known = new Set(current.items.map((item) => item.id));
    const added = chat.lines.filter((line) => !known.has(line.id));
    if (added.length === 0) return current;
    return { ...current, items: [...current.items, ...added].sort((a, b) => Date.parse(a.created_at) - Date.parse(b.created_at)) };
  });
}

const quote = (text: string) => (text.length > quoteLength ? `${text.slice(0, quoteLength - 1)}…` : text);

// startLiveChats holds one wait for live chats until stop is called (the poll says no channel answers live any
// more, the person signed out, the tab closes). The first call answers at once, so the marks show; every later
// one waits for a change. onWaiting gets the chats that started waiting since the last answer, never the ones
// already waiting when the tab opened (the list on screen shows them).
export function startLiveChats(client: QueryClient, onWaiting: (chats: WaitingChat[]) => void): () => void {
  let stopped = false;
  let controller: AbortController | undefined;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let cursor: string | undefined;
  let failures = 0;
  let first = true;
  const announced = new Set<string>();
  let previous = new Map<string, LiveChat>();
  const later = (ms: number) => { timer = setTimeout(ask, ms); };
  function ask() {
    if (stopped) return;
    controller = new AbortController();
    const giveUp = setTimeout(() => controller?.abort(), giveUpAfter);
    fetchLiveChats(cursor, first ? 0 : waitSeconds, controller.signal).then((list) => {
      clearTimeout(giveUp);
      if (stopped) return;
      failures = 0;
      cursor = list.now;
      const next = new Map(list.chats.map((chat) => [chat.conversation_id, chat]));
      const waiting: WaitingChat[] = [];
      let started = false;
      for (const chat of list.chats) {
        mergeLines(client, chat);
        const before = previous.get(chat.conversation_id);
        // Whether a reply goes into the chat decides whether a trial takes it: the open conversation is read again.
        if (!first && (before?.visitor.here !== chat.visitor.here || before.state !== chat.state)) void client.invalidateQueries({ queryKey: ['conversations', 'one', chat.conversation_id] });
        if (!before) started = true;
        // A delivery the chat showed (seen), an answer or an end changes the timeline's marks: an open one reloads.
        else if (before.visitor.seen_at !== chat.visitor.seen_at || before.state !== chat.state || before.answered_at !== chat.answered_at) {
          void client.invalidateQueries({ queryKey: ['messages', chat.conversation_id] });
        }
        if (chat.state !== 'waiting' || announced.has(chat.conversation_id)) continue;
        announced.add(chat.conversation_id);
        if (first) continue;
        const line = chat.lines.find((item) => item.kind === 'incoming');
        waiting.push({ id: chat.conversation_id, contact: chat.contact.name, text: quote(line?.body ?? chat.subject) });
      }
      for (const id of previous.keys()) if (!next.has(id)) void client.invalidateQueries({ queryKey: ['conversations', 'one', id] });
      previous = next;
      setLiveChats(list.chats, list.now);
      // A chat that started is a conversation the list may not hold yet.
      if (started && !first) void client.invalidateQueries({ queryKey: ['conversations'] });
      first = false;
      if (waiting.length > 0) onWaiting(waiting);
      later(0);
    }, (error: unknown) => {
      clearTimeout(giveUp);
      if (stopped || error instanceof SignedOut) return;
      failures += 1;
      const backoff = Math.min(longestPause, firstPause * 2 ** (failures - 1));
      const pause = Math.max(firstPause, backoff / 2 + Math.random() * (backoff / 2));
      later(error instanceof Busy && error.seconds > 0 ? Math.max(pause, error.seconds * 1_000) : pause);
    });
  }
  ask();
  return () => {
    stopped = true;
    clearTimeout(timer);
    controller?.abort();
    setLiveChats([]);
  };
}
