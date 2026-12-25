import { lazyPart } from '../../ui/lazy-part';

// Settings → Built-in AI → Lookups, in a chunk of its own: the settings page carries none of it.
export const aiLookupsPart = lazyPart(() => import('./ai-lookups-panel'));
