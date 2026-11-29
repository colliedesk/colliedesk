import { expect, test } from 'vitest';
import type { BacktestCounts } from '../../api/backtests';
import { backtestEntryMessages as e, replayed, stopSentence, usd } from './backtest-entry-messages';
import type { StoppedRun } from './backtest-entry-messages';

// The stop sentence (spec §6): one source of counts, the same words in the report, the entries and the email.
const counts = (over: Partial<BacktestCounts> = {}): BacktestCounts => ({ sampled: 10, drafted: 0, scored: 0, failed: 0, pending: 10, removed: 0, sorted: 0, sort_size: 0, ...over });
const run = (over: Partial<StoppedRun> = {}): StoppedRun => ({ state: 'cancelled', error_code: 'cancelled', started_at: '2026-11-29T08:00:00Z',
  counts: counts(), stopped_by: { name: 'Mai' }, ...over });

test('a run stopped by a person at 1 of 10 before anything was scored says so, with no number in the tail', () => {
  expect(stopSentence(run({ counts: counts({ drafted: 1, pending: 9 }) }))).toEqual({
    head: 'Stopped by Mai at 1 of 10.', tail: 'Nothing was scored, so there are no scores yet.',
  });
});

test('one scored is "that one", never "those 1"', () => {
  expect(stopSentence(run({ counts: counts({ drafted: 2, scored: 1, pending: 8 }) }))?.tail).toBe('1 scored. The numbers below count that one.');
});

test('several scored, some failed: the tail counts the scored ones and names the others', () => {
  expect(stopSentence(run({ counts: counts({ drafted: 6, scored: 6, failed: 2, pending: 2 }) }))).toEqual({
    head: 'Stopped by Mai at 8 of 10.', tail: '6 scored, 2 could not be. The numbers below count those 6.',
  });
  expect(stopSentence(run({ counts: counts({ drafted: 6, scored: 6, pending: 4 }) }))?.tail).toBe('6 scored. The numbers below count those 6.');
});

test('a stop with no person names nobody', () => {
  expect(stopSentence(run({ stopped_by: null, counts: counts({ drafted: 3, scored: 3, pending: 7 }) }))?.head).toBe('Stopped at 3 of 10.');
});

test('cancelled before it started counts nothing', () => {
  expect(stopSentence(run({ started_at: null }))).toEqual({ head: 'Cancelled by Mai before it started.', tail: 'Nothing was replayed or scored.' });
});

test('a failure says its reason in the head and counts the same way', () => {
  expect(stopSentence(run({ state: 'failed', error_code: 'ai_allowance_reached', stopped_by: null, counts: counts({ drafted: 4, scored: 3, pending: 6 }) }))).toEqual({
    head: 'Stopped at 4 of 10: this month’s AI allowance is used up.', tail: '3 scored. The numbers below count those 3.',
  });
  expect(stopSentence(run({ state: 'failed', error_code: 'provider_gone', stopped_by: null }))?.head).toBe('Stopped at 0 of 10: its provider was removed.');
  expect(stopSentence(run({ state: 'failed', error_code: 'something_new', stopped_by: null }))?.head).toBe('Stopped at 0 of 10: the provider could not answer.');
});

test('a finished or live run has no stop sentence', () => {
  expect(stopSentence(run({ state: 'finished' }))).toBeUndefined();
  expect(stopSentence(run({ state: 'running' }))).toBeUndefined();
});

test('the short forms count from the same numbers', () => {
  const stopped = counts({ drafted: 1, pending: 9 });
  expect(e.nothingScoredHelp(replayed(stopped), stopped.sampled)).toBe('Stopped at 1 of 10. Nothing was scored.');
  expect(e.partClose(44, 88, 200)).toBe('AI backtest: 44% close on 88 of 200 scored');
  expect(e.draftsOffHelp(1, null)).toBe('Replays 1 resolved conversation.');
  expect(e.confirmLine(1, '$0.02')).toBe('1 conversation · about $0.02 on your key');
});

test('a cost above 0 never reads as $0.000', () => {
  expect(usd(7_000)).toBe('$0.007');
  expect(usd(31)).toBe('<$0.001');
  expect(usd(0.3)).toBe('<$0.001');
  expect(usd(500)).toBe('$0.001');
  expect(usd(0)).toBe('$0.00');
  expect(usd(81_300)).toBe('$0.08');
});
