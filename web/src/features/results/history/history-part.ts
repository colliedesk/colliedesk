import { lazyPart } from '../../../ui/lazy-part';

// "In your history" is its own chunk inside Results: the numbers page never downloads it.
export const historyPart = lazyPart(() => import('./history-view'));
