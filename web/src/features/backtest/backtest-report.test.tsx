import { fireEvent, render, screen, within } from '@testing-library/react';
import type { ReactNode } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { backtestSchema } from '../../api/backtests';
import type { Backtest, BacktestRowPage } from '../../api/backtests';
import { BacktestReport } from './backtest-report';
import type { BacktestReportProps } from './backtest-report';

const id = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
const model = { source: 'server' as const, provider_id: null, provider_label: 'Colliedesk AI', model: 'claude-haiku-5-5' };
const longTag = 'refund-request-after-the-annual-plan-renewal-was-charged-twice';
function run(overrides: Partial<Backtest> = {}): Backtest {
  return backtestSchema.parse({
    id: id(1), state: 'finished', error_code: null, trigger: 'import', knowledge: 'as_of_reply', purpose: 'backtest', requested_size: 230,
    counts: { sampled: 230, drafted: 226, scored: 226, failed: 4, pending: 0, removed: 1, sorted: 0, sort_size: 0, sort_pending: 0, no_procedure: 0, pick_failed: 0 },
    replies: { with_reply: 230, resolved: 240 }, kb_left_out: 3, draft: model, judge: model, grader_version: 'grade-1', estimate_micro_usd: 710_000,
    cost_micro_usd: 700_000, provider_cost: null, seconds_per_draft: 0.4, requested_by: { id: id(9), name: 'Mai' }, stopped_by: null,
    created_at: '2026-11-29T02:12:00Z', started_at: '2026-11-29T02:12:00Z', finished_at: '2026-11-29T02:38:00Z',
    totals: { close: 93, partly: 81, off: 52 },
    by_tag: [{ tag_id: null, name: '', replayed: 40, close: 10, partly: 20, off: 10 }, { tag_id: id(20), name: longTag, replayed: 60, close: 30, partly: 20, off: 10 },
      { tag_id: id(21), name: 'login', replayed: 3, close: 3, partly: 0, off: 0 }],
    by_cause: [{ cause: 'needed_lookup', count: 40 }, { cause: 'missing_knowledge', count: 70 }], by_type: [], sorting: null, group_id: id(1), group_position: 1, sample_of_run_id: null, procedures: [], by_procedure: [], procedure_sources_left_out: 0, group: [], before: null,
    ...overrides,
  });
}
const link = (children: ReactNode, className?: string) => <a href="#" className={className}>{children}</a>;
function report(overrides: Partial<BacktestReportProps> = {}) {
  const props: BacktestReportProps = {
    run: run(), runs: [run()], loading: false, failed: false, onRetry: () => {}, timezone: 'UTC',
    access: { isAdmin: true, readsRows: true, readsText: true, writesArticles: true }, filter: {}, onFilter: vi.fn(), rowsLoading: false, page: 1, onPage: () => {},
    links: { filter: (_filter, children, className) => link(children, className), sorted: (_filter, children, className) => link(children, className),
      conversation: (_id, children, className) => link(children, className), row: (_id, children, className) => link(children, className), run: () => {}, runLink: (_r: string, children: ReactNode) => link(children),
      writeArticle: <a href="#">Write an article</a>, addProvider: <a href="#">Add your own provider</a> },
    onRun: () => {}, onStop: () => {}, onDelete: () => {}, ...overrides,
  };
  render(<BacktestReport {...props} />);
  return props;
}
const rows = (items: BacktestRowPage['items']): BacktestRowPage => ({ items, total: items.length, next_before: null });

describe('the report of a finished run', () => {
  it('the three shares add up to 100 and each opens its rows; time under a second reads "<1 s"', () => {
    report();
    const totals = screen.getByRole('region', { name: 'How close the drafts came' });
    // 93/81/52 of 226 is 41.2/35.8/23.0: largest remainder gives 41 + 36 + 23.
    expect(within(totals).getByRole('link', { name: '41%' })).toBeInTheDocument();
    expect(within(totals).getByRole('link', { name: '36%' })).toBeInTheDocument();
    expect(within(totals).getByRole('link', { name: '23%' })).toBeInTheDocument();
    expect(within(totals).getByText('<1 s a draft')).toBeInTheDocument();
    expect(within(totals).getByText('226 of 230 scored')).toBeInTheDocument();
    expect(screen.getByText('1 conversation removed by an import undo is not counted.')).toBeInTheDocument();
    expect(screen.getByText(/3 articles left out\./)).toBeInTheDocument();
    expect(screen.getByText(/Run Nov 29, 2:12\sAM, after the import/)).toBeInTheDocument();
  });

  it('By tag sorts by replayed, keeps "No tag" last, folds small tags, and keeps Partly and Off under each tag', () => {
    report();
    const table = screen.getByRole('table');
    const heads = within(table).getAllByRole('rowheader').map((cell) => cell.firstChild?.textContent);
    expect(heads).toEqual([longTag, 'No tag']);
    expect(within(table).getByText('Partly 33% · Off 17%')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Tags under 5 conversations: 1 more' }));
    expect(within(table).getAllByRole('rowheader')).toHaveLength(3);
  });

  it('Why drafts missed is ordered by count and offers an article for knowledge only to who may write one', () => {
    report({ access: { isAdmin: false, readsRows: true, readsText: true, writesArticles: false } });
    const causes = screen.getByRole('region', { name: 'Why drafts missed' });
    expect(within(causes).getAllByRole('link').map((item) => item.textContent)).toEqual(['Not in your knowledge base', 'Needed a lookup in another system']);
    expect(screen.queryByText('Write an article')).not.toBeInTheDocument();
  });

  it('a run stopped before any score shows what it spent, and "—" when it spent nothing', () => {
    const none = { sampled: 10, drafted: 1, scored: 0, failed: 0, pending: 9, removed: 0, sorted: 0, sort_size: 0, sort_pending: 0, no_procedure: 0, pick_failed: 0 };
    report({ run: run({ state: 'cancelled', error_code: 'cancelled', counts: { ...none }, totals: { close: 0, partly: 0, off: 0 }, cost_micro_usd: 81_300 }) });
    const totals = screen.getByRole('region', { name: 'How close the drafts came' });
    expect(within(totals).getByText('$0.08')).toBeInTheDocument();
    expect(within(totals).getByText('spent before any score')).toBeInTheDocument();
  });

  it('a run stopped before it spent anything shows "—" for its cost, with no line under it', () => {
    const none = { sampled: 10, drafted: 0, scored: 0, failed: 0, pending: 10, removed: 0, sorted: 0, sort_size: 0, sort_pending: 0, no_procedure: 0, pick_failed: 0 };
    report({ run: run({ state: 'cancelled', error_code: 'cancelled', counts: { ...none }, totals: { close: 0, partly: 0, off: 0 }, cost_micro_usd: 0 }) });
    const totals = screen.getByRole('region', { name: 'How close the drafts came' });
    expect(within(totals).queryByText('spent before any score')).not.toBeInTheDocument();
    expect(within(totals).getAllByText('—').length).toBeGreaterThanOrEqual(4);
  });

  it('a very cheap run never reads $0.000 a draft', () => {
    report({ run: run({ cost_micro_usd: 7_000 }) });
    const totals = screen.getByRole('region', { name: 'How close the drafts came' });
    expect(within(totals).getByText('$0.007')).toBeInTheDocument();
    expect(within(totals).getByText('<$0.001 a draft, scoring included')).toBeInTheDocument();
  });

  it('a row without a score says why', () => {
    report({ run: run({ state: 'cancelled', error_code: 'cancelled' }), rows: rows([
      { conversation_id: id(31), number: 17901, subject: 'Export is empty', tags: [], state: 'failed', score: null, cause: null, similarity: null, procedure: null, handed_off: false, replay_at: '2026-09-20T00:00:00Z', error_code: 'timeout' },
      { conversation_id: id(32), number: 17902, subject: 'Login loop', tags: [], state: 'queued', score: null, cause: null, similarity: null, procedure: null, handed_off: false, replay_at: '2026-09-21T00:00:00Z', error_code: null },
    ]) });
    expect(screen.getByText('Not scored: the provider did not answer in time')).toBeInTheDocument();
    expect(screen.getByText('Not replayed: the run stopped')).toBeInTheDocument();
  });

  it('filters with no match say so, with Clear filters, and the chip keeps the whole tag name', () => {
    const props = report({ filter: { tag: id(20), score: 'off' }, rows: rows([]) });
    expect(screen.getByText('No conversation matches these filters.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: `Remove Tag: ${longTag}` })).toBeInTheDocument();
    fireEvent.click(screen.getAllByRole('button', { name: 'Clear filters' })[0]);
    expect(props.onFilter).toHaveBeenCalledWith({});
  });

  it('rows opened from an auto-answer number show their chip, and the chip takes it away', () => {
    const props = report({ filter: { auto_answer: 'wrong' }, rows: rows([]) });
    fireEvent.click(screen.getByRole('button', { name: 'Remove Auto-answer: wrong' }));
    expect(props.onFilter).toHaveBeenCalledWith({});
  });

  it('the auto-answer card stands under the totals', () => {
    report({ autoAnswer: <section aria-label="Auto-answer on replay" /> });
    expect(screen.getByRole('region', { name: 'Auto-answer on replay' })).toBeInTheDocument();
  });

  it('without conversations:read the numbers are plain and the rows card says which permission it needs', () => {
    report({ access: { isAdmin: false, readsRows: false, readsText: false, writesArticles: false } });
    expect(screen.queryByRole('link', { name: '41%' })).not.toBeInTheDocument();
    expect(screen.getByText('41%')).toBeInTheDocument();
    expect(screen.getByText('Seeing them needs the Read conversations permission.')).toBeInTheDocument();
  });

  it('a live run shows its progress from the counts, with Stop for an admin', () => {
    report({ run: run({ state: 'running', finished_at: null, counts: { sampled: 230, drafted: 45, scored: 45, failed: 2, pending: 183, removed: 0, sorted: 0, sort_size: 0, sort_pending: 0, no_procedure: 0, pick_failed: 0 } }) });
    expect(screen.getByRole('heading', { name: 'Replaying 47 of 230 conversations' })).toBeInTheDocument();
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuetext', '47 of 230 replayed, 45 scored');
    expect(screen.getByText(/^45 scored · \$0\.70 of about \$0\.71 spent · emailed when ready$/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Stop' })).toBeInTheDocument();
  });
});
