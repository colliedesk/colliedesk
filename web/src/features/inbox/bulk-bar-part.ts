import { lazyPart } from '../../ui/lazy-part';

// The actions on ticked rows come with their own chunk: they show only once a row is ticked, and the inbox asks for the
// chunk as soon as its list has rows, so the first tick shows them at once.
export const bulkBarPart = lazyPart(() => import('./bulk-action-bar'));
