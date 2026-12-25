// The rating lines of the timeline (a request waiting, sent, rated with its comment, or cancelled) load with the
// auto-answer lines (auto-answer-marks re-exports them): one lazy chunk for the timeline's lines, and only a
// conversation that has one loads it. The first bundle carries none of it.
export { autoAnswerPart as satisfactionPart } from './auto-answer-part';
