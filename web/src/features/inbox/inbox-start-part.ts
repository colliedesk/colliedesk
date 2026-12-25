import { lazyPart } from '../../ui/lazy-part';

// The start pane of a brand-new workspace is a chunk of its own: an inbox with conversations never loads it.
export const inboxStartPart = lazyPart(() => import('./inbox-start'));
