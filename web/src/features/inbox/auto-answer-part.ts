import { lazyPart } from '../../ui/lazy-part';

// The auto-answer lines of the timeline (what AI would have sent, later its own replies and their checks) are a chunk
// of their own, loaded only by a conversation that has one: the first bundle carries none of it.
export const autoAnswerPart = lazyPart(() => import('./auto-answer-marks'));
