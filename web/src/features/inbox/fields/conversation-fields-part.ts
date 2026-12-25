import { lazyPart } from '../../../ui/lazy-part';

// The team's own fields (#443) load in their own chunk: the first bundle carries none of them.
export const fieldsPart = lazyPart(() => import('./conversation-fields'));
