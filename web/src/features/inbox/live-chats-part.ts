import { lazyPart } from '../../ui/lazy-part';

// The wait for live chats (live-chats.ts) comes from its own chunk, loaded only while a help chat channel answers live.
export const liveChatsPart = lazyPart(() => import('./live-chats'));
