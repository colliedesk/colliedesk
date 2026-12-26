import { lazyPart } from '../../../ui/lazy-part';

// The Group row of the details, the Assignee row of a conversation in a group and the sidebar's groups (#442) load
// in their own chunk.
export const groupPart = lazyPart(() => import('./group-row'));
