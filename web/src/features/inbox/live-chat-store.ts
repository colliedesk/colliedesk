import { useSyncExternalStore } from 'react';
import type { LiveChat } from './live-chats';

// The live chats the app's one wait last heard (live-chats.ts writes them), by conversation: the inbox list's marks,
// the open conversation's line and its reply box read them. Outside React Query, so a screen drawn without the app's
// query client (a test, a page of its own) reads none instead of failing. Empty while no wait runs.
let chats: ReadonlyMap<string, LiveChat> = new Map();
// When the wait last answered: typing it reported fades a few seconds after.
let heard = 0;
// How far this browser's clock runs ahead of the server's, from the wait's `now`: times the server stamped compare with it.
let ahead = 0;
export const liveChatsHeardAt = () => heard;
export const serverNow = () => Date.now() - ahead;
const listeners = new Set<() => void>();

export function setLiveChats(next: LiveChat[], now?: string) {
  chats = new Map(next.map((chat) => [chat.conversation_id, chat]));
  heard = Date.now();
  if (now) ahead = heard - Date.parse(now);
  for (const listener of listeners) listener();
}

const subscribe = (listener: () => void) => {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
};
const read = () => chats;

// useLiveChats reads every live chat the wait knows, by conversation.
export function useLiveChats(): ReadonlyMap<string, LiveChat> {
  return useSyncExternalStore(subscribe, read, read);
}

// useLiveChat reads the live chat of one conversation, if the wait knows it.
export function useLiveChat(conversationId: string | undefined): LiveChat | undefined {
  const all = useLiveChats();
  return conversationId ? all.get(conversationId) : undefined;
}
