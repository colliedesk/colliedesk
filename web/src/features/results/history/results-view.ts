import type { ResultsHistory } from '../../../api/results-history';

export type ResultsView = 'history' | 'numbers';

// asView reads ?view= as the address holds it: any other word names no view.
export const asView = (view: unknown): ResultsView | undefined => (view === 'history' || view === 'numbers' ? view : undefined);

// shownView picks what /results shows. ?view= wins. Without it a trial with an imported history opens on the history;
// everyone else on the numbers. Undefined while that is not known yet (the session or the history is loading).
export function shownView(view: ResultsView | undefined, trial: boolean | undefined, history: ResultsHistory | undefined, historyFailed: boolean): ResultsView | undefined {
  if (view) return view;
  if (trial === undefined) return undefined;
  if (!trial) return 'numbers';
  if (history) return history.state === 'computing' || history.state === 'ready' ? 'history' : 'numbers';
  return historyFailed ? 'numbers' : undefined;
}
