import { lazyPart } from '../../ui/lazy-part';

// The AI drafts above the reply box (the waiting one and Earlier drafts) come with their own chunk. The inbox asks for
// it as soon as it is on screen: the drafts arrive with a request of their own, after it.
export const replyDraftPart = lazyPart(() => import('./reply-draft-card'));
