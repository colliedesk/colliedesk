import { lazyPart } from '../../../ui/lazy-part';

// Settings → Built-in AI → Procedures, in a chunk of its own: the settings page carries none of it.
export const proceduresPart = lazyPart(() => import('./procedures-panel'));
