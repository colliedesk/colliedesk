import { lazyPart } from '../../ui/lazy-part';

// The AI backtest's report, its rows side by side and its run dialog are one chunk. The routes (app.tsx) load it as
// their page; the entries (the Results card, the import line, the Settings tab) open the dialog from it and load it
// ahead when the pointer or the focus reaches the button. Nothing else here: app.tsx imports this file.
export const backtestPart = lazyPart(() => import('./backtest-route'));
