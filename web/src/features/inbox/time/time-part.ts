import { lazyPart } from '../../../ui/lazy-part';

// Time logging in a conversation's details loads in its own chunk: the first bundle carries none of it.
export const timePart = lazyPart(() => import('./time-log'));
