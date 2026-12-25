import type { BacktestCounts } from '../../api/backtests';

// The AI backtest's words for its entries (the Results card, the import line, the Settings tab) and every sentence
// that counts a run. One English file per chunk, as results-messages.ts; the report's own words
// (backtest-messages.ts) spread these, so the report, the entries and the email say one thing with one count.
// The email says the same (server/internal/ai/backtest_email.go; a Go test holds the strings equal).

export const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

// stopReason says in words why a run or a row stopped (an error code from the API).
export const stopReason = (code: string): string => ({
  ai_allowance_reached: 'this month’s AI allowance is used up', provider_gone: 'its provider was removed',
  interrupted: 'it was interrupted, run it again', over_estimate: 'it cost more than its estimate', workspace_locked: 'the workspace is locked',
  refused: 'the model declined to answer', too_long: 'the answer was too long', empty_answer: 'the answer was empty', invalid_answer: 'the score could not be read',
  auth: 'the provider refused its key', quota_exhausted: 'the provider account is out of credit', model_not_found: 'the model is not available',
  procedure_pick_failed: 'AI could not choose a procedure',
  timeout: 'the provider did not answer in time', rate_limited: 'the provider was busy', overloaded: 'the provider was busy',
} as Record<string, string>)[code] ?? 'the provider could not answer';

// A cost above 0 never reads $0.000: under half a tenth of a cent it is "<$0.001".
export const usd = (micro: number) => (micro > 0 && micro < 500 ? '<$0.001' : micro > 0 && micro < 10_000 ? `$${(micro / 1e6).toFixed(3)}` : `$${(micro / 1e6).toFixed(2)}`);
// usdFine shows a cost a draft to the hundredth of a cent, so two models that differ never read the same.
export const usdFine = (micro: number) => (micro > 0 && micro < 50 ? '<$0.0001' : micro > 0 && micro < 10_000 ? `$${(micro / 1e6).toFixed(4)}` : usd(micro));

// replayed is how far a run got: a draft was tried (written, or failed). What its numbers count is what was scored.
// A try replays a conversation no procedure fitted too: it only goes no further than the pick.
export const replayed = (counts: BacktestCounts) => counts.drafted + counts.failed + counts.no_procedure;

// What a run's end tells: how it ended and what the numbers below it count.
export interface StopSentence { head: string; tail: string }
export interface StoppedRun { state: string; error_code: string | null; started_at: string | null; counts: BacktestCounts; stopped_by: { name: string } | null }

// scoredTail says what the numbers count once a run stopped: those scored, never those reached; none scored has no number.
function scoredTail({ scored, failed }: BacktestCounts): string {
  if (scored === 0) return 'Nothing was scored, so there are no scores yet.';
  const could = failed > 0 ? `, ${failed} could not be` : '';
  return scored === 1 ? `1 scored${could}. The numbers below count that one.` : `${scored} scored${could}. The numbers below count those ${scored}.`;
}

// sortedTail says what the sorting numbers count once a run stopped before replaying: those sorted; none has no number.
function sortedTail(sorted: number, replayedToo: boolean): string {
  const lead = replayedToo ? 'Nothing was replayed. ' : '';
  if (sorted === 0) return replayedToo ? 'Nothing was sorted or replayed.' : 'Nothing was sorted.';
  return sorted === 1 ? `${lead}The ${replayedToo ? 'sorting ' : ''}numbers ${replayedToo ? '' : 'below '}count that one.`
    : `${lead}The ${replayedToo ? 'sorting ' : ''}numbers ${replayedToo ? '' : 'below '}count those ${sorted}.`;
}

// stopSentence is the notice of a run that ended early (stopped by a person or by the server, failed, cancelled before
// it started); undefined for a run that finished or still runs.
export function stopSentence(run: StoppedRun): StopSentence | undefined {
  const by = run.stopped_by ? ` by ${run.stopped_by.name}` : '';
  const { counts } = run;
  const at = `${replayed(counts)} of ${counts.sampled}`;
  const ended = run.state === 'cancelled' || run.state === 'failed';
  if (!ended) return undefined;
  const why = run.state === 'failed' ? `: ${stopReason(run.error_code ?? 'failed')}` : '';
  if (run.state === 'cancelled' && run.started_at === null) return { head: `Cancelled${by} before it started.`, tail: 'Nothing was sorted, replayed or scored.' };
  // A run with too few replies only sorts: its numbers are the sorting's.
  if (counts.sampled === 0 && counts.sort_size > 0) {
    return { head: `Stopped${by} at ${counts.sorted} of ${counts.sort_size} sorted${why}.`, tail: sortedTail(counts.sorted, false) };
  }
  // Stopped while it sorted (some left to sort): nothing was replayed yet, so the numbers are the sorting's,
  // never "0 of 0" (sort_pending above 0 means there was something to sort).
  if (counts.sort_pending > 0) return { head: `Stopped${by} while sorting, at ${counts.sorted} of ${counts.sort_size} sorted${why}.`, tail: sortedTail(counts.sorted, true) };
  return { head: `Stopped${by} at ${at}${why}.`, tail: scoredTail(counts) };
}

export const backtestEntryMessages = {
  usd,
  usdFine,
  title: 'AI backtest',
  docs: 'https://colliedesk.com/docs/ai-backtest',
  open: 'Open',
  openBacktest: 'Open the backtest',
  runBacktest: 'Run backtest',
  stop: 'Stop',
  stopFailed: 'The backtest could not be stopped. Try again.',
  delete: 'Delete…',
  retry: 'Try again',
  learnMore: 'Learn more',
  // Offers, before any run, and why none can start: the same words on the report, the entries and the tab.
  draftsOffTitle: 'See how AI drafts would answer your tickets',
  draftsOffHelp: (n: number, cost: string | null) => `Replays ${plural(n, 'resolved conversation', 'resolved conversations')}.${cost ? ` About ${cost}.` : ''}`,
  draftsOffFoot: 'Reply drafts were off at the import, so it did not start.',
  draftsOffShort: 'Reply drafts were off, so it did not start.',
  importOffer: 'See how AI drafts would answer these tickets',
  noProviderTitle: 'Add an AI provider to run a backtest',
  noProviderHelp: 'Drafts and scores come from a model you choose.',
  addProvider: 'Add provider',
  pickDraftsTitle: 'Pick a model for reply drafts to run a backtest',
  pickDraftsHelp: 'Backtests draft with the Reply drafts model, on or off.',
  pickDraftsShort: 'Backtests draft with the Reply drafts model.',
  pickDrafts: 'Open Reply drafts',
  nothingTitle: 'Nothing to replay yet',
  nothingHelp: 'Import your history or resolve a few conversations first.',
  openImport: 'Open import',
  allowanceTooLowTitle: 'This month’s AI allowance is too low for a backtest',
  allowanceShort: (left: string, replays: number, needed: string) => `${left} of AI left this month; ${replays} replays need about ${needed}.`,
  addOwnProvider: 'Add your own provider',
  cannotStartTitle: 'A backtest cannot start now',
  estimateFailed: 'The estimate could not be read',
  loadFailed: 'The backtest could not be loaded',
  loadFailedHelp: 'Check your connection and try again.',
  noRunYet: 'No backtest yet',
  adminRunsOne: 'An admin can run one.',
  adminRuns: 'An admin can run the backtest again.',
  // The first run on the workspace's own key waits for an admin to confirm its estimate (it bills that key).
  confirmTitle: 'Confirm the estimate to run your backtest',
  confirmLine: (n: number, cost: string | null) => `${plural(n, 'conversation', 'conversations')}${cost ? ` · about ${cost}` : ''} on your key`,
  confirmLineFull: (n: number, provider: string, cost: string | null) => `${plural(n, 'conversation', 'conversations')} · ${provider}${cost ? ` · about ${cost}` : ''} on your key`,
  importConfirmHelp: (cost: string | null) => (cost ? `Your drafts use your own key: about ${cost}.` : 'Your drafts use your own key.'),
  reviewConfirm: 'Review and confirm',
  waitsForAdmin: 'The backtest waits for an admin',
  adminConfirms: 'An admin confirms its cost first, on your own AI key.',
  adminConfirmsShort: 'An admin confirms its cost first.',
  // A run's short forms, from the same counts as the report's notice.
  replaying: (done: number, n: number) => `AI backtest: replaying ${done} of ${n}`,
  replayingHelp: 'We email you when it is ready.',
  ready: (close: number) => `AI backtest: drafts close on ${close}% of tickets`,
  partClose: (close: number, scored: number, n: number) => `AI backtest: ${close}% close on ${scored} of ${n} scored`,
  nothingScored: 'AI backtest: no draft scored',
  nothingScoredHelp: (done: number, n: number) => `Stopped at ${done} of ${n}. Nothing was scored.`,
  notEnoughTitle: 'Too few agent replies to replay',
  sortOnlyLead: 'Too few agent replies to replay: it sorts your inbox.',
  draftsOffSortOnly: (sorts: number, cost: string | null) => `Too few replies to replay; sorts ${plural(sorts, 'conversation', 'conversations')}.${cost ? ` About ${cost}.` : ''}`,
  automatedLine: (automated: number, sorted: number, pct: number) => `Automated mail: ${automated} of ${sorted} (${pct}%)`,
  allowanceNoSort: (left: string) => `${left} of AI left this month: not enough to sort your inbox.`,
  scoredOf: (scored: number, n: number) => `${scored} of ${n} scored`,
  drafts: (n: number) => plural(n, 'draft', 'drafts'),
  score: { close: 'Close', partly: 'Partly', off: 'Off' },
  // The Settings → AI → Backtest tab.
  tab: 'Backtest',
  tabLead: 'Replays past tickets and scores each AI draft.',
  tabEmpty: 'No run yet. It starts after an import when drafts are on.',
  tabFoot: 'Runs, cost and time are listed in Usage too.',
  alreadyRunning: 'A backtest is already running.',
  joinNames: (names: string[]) => (names.length <= 1 ? names.join('') : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`),
  procedureRun: 'Procedures',
  runLine: (n: number, then: boolean, model: string) => `${plural(n, 'conversation', 'conversations')} · ${then ? 'as it was then' : 'as it is now'} · ${model}`,
  runMenu: (when: string) => `Actions for the run of ${when}`,
  runState: {
    queued: 'Waiting to start', running: (done: number, n: number) => `Replaying ${done} of ${n}`, finished: (close: number) => `Close ${close}%`,
    waiting: 'Waiting', cancelled: 'Stopped', cancelledBefore: 'Cancelled', failed: 'Failed', not_enough_replies: 'Too few replies',
  },
};
