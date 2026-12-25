import { fireEvent, render, screen, within } from '@testing-library/react';
import type { ReactNode } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { backtestSchema } from '../../api/backtests';
import type { Backtest, BacktestFilter, BacktestRowPage } from '../../api/backtests';
import { BacktestReport } from './backtest-report';
import type { BacktestReportProps } from './backtest-report';

const id = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
const model = { source: 'server' as const, provider_id: null, provider_label: 'Colliedesk AI', model: 'claude-haiku-5-5' };
const tally = (change: Partial<Backtest['by_procedure'][number]>) => ({ id: id(20), name: 'Refund request', version: 4, chosen: 61, scored: 50, close: 36, partly: 9, off: 5, needed_lookup: 9, handed_off: 5, ...change });
const byProcedure = [tally({}), tally({ id: id(21), name: 'Late delivery', chosen: 48, scored: 48, close: 21, partly: 17, off: 10, needed_lookup: 21, handed_off: 0 }),
  tally({ id: id(22), name: 'Change of address', version: 1, chosen: 7, scored: 7, close: 5, partly: 1, off: 1, needed_lookup: 0, handed_off: 2 })];

function run(overrides: Record<string, unknown> = {}): Backtest {
  return backtestSchema.parse({
    id: id(1), state: 'finished', error_code: null, trigger: 'manual', knowledge: 'as_of_reply', purpose: 'procedures', requested_size: 200,
    counts: { sampled: 200, drafted: 116, scored: 114, failed: 2, pending: 0, removed: 0, sorted: 0, sort_size: 0, sort_pending: 0, no_procedure: 82, pick_failed: 2 },
    replies: { with_reply: 200, resolved: 240 }, kb_left_out: 0, draft: model, judge: model, grader_version: 'grade-1', estimate_micro_usd: 4_100_000,
    cost_micro_usd: 3_000_000, provider_cost: null, seconds_per_draft: 2, requested_by: { id: id(9), name: 'Alice Agent' }, stopped_by: null,
    created_at: '2026-12-24T10:00:00Z', started_at: '2026-12-24T10:00:00Z', finished_at: '2026-12-24T10:14:00Z',
    totals: { close: 62, partly: 27, off: 25 }, by_tag: [{ tag_id: null, name: '', replayed: 114, close: 62, partly: 27, off: 25 }], by_cause: [{ cause: 'needed_lookup', count: 30 }], by_type: [],
    sorting: null, group_id: id(1), group_position: 1, sample_of_run_id: null, procedure_sources_left_out: 0, group: [], before: null,
    procedures: byProcedure.map(({ id: procedureId, name, version }) => ({ id: procedureId, name, version })), by_procedure: byProcedure, ...overrides,
  });
}

// A link says the filter it opens, so a test reads where each number leads.
const filterLink = (filter: BacktestFilter, children: ReactNode, className?: string) => <a href={`#${new URLSearchParams(filter as Record<string, string>)}`} className={className}>{children}</a>;
const link = (children: ReactNode) => <a href="#">{children}</a>;
function report(overrides: Partial<BacktestReportProps> = {}) {
  const shown = overrides.run ?? run();
  const props: BacktestReportProps = {
    runs: [shown], loading: false, failed: false, onRetry: () => {}, timezone: 'UTC',
    access: { isAdmin: true, readsRows: true, readsText: true, writesArticles: true }, filter: {}, onFilter: vi.fn(), rowsLoading: false, page: 1, onPage: () => {},
    links: { filter: filterLink, sorted: (_filter, children) => link(children), conversation: (_id, children) => link(children), row: (_id, children) => link(children),
      run: () => {}, runLink: (_r: string, children: ReactNode) => link(children), writeArticle: <a href="#">Write an article</a>, addProvider: <a href="#">Add your own provider</a> },
    onRun: () => {}, onRunAgain: () => {}, onStop: () => {}, onDelete: () => {}, ...overrides, run: shown,
  };
  render(<BacktestReport {...props} />);
  return props;
}
const card = () => screen.getByRole('region', { name: 'By procedure' });
const rowOf = (name: string) => within(card()).getByRole('rowheader', { name: new RegExp(`^${name}`) }).closest('tr') as HTMLElement;
const hrefs = (element: HTMLElement) => within(element).getAllByRole('link').map((item) => item.getAttribute('href'));

describe('the report of a try of procedures', () => {
  it('is titled as a try, leads with By procedure and leaves out By tag', () => {
    report();
    expect(screen.getByRole('heading', { level: 1, name: 'Try of procedures' })).toBeInTheDocument();
    expect(screen.queryByText('How AI drafts would have answered your past tickets.')).not.toBeInTheDocument();
    expect(card()).toHaveTextContent('AI found a procedure for 116 of 198 conversations.');
    const headings = screen.getAllByRole('heading', { level: 2 }).map((item) => item.textContent);
    expect(headings[0]).toBe('By procedure');
    expect(headings).not.toContain('By tag');
  });

  it('says each procedure’s share, what it needed and what it handed over, every number opening its conversations', () => {
    report();
    const refund = rowOf('Refund request');
    expect(refund).toHaveTextContent('Version 4 · 9 needed a lookup · 5 handed to a person');
    expect(within(refund).getByRole('link', { name: '61' })).toHaveAttribute('href', `#procedure=${id(20)}`);
    expect(within(refund).getByRole('link', { name: '72%' })).toHaveAttribute('href', `#procedure=${id(20)}&score=close`);
    expect(hrefs(refund)).toEqual(expect.arrayContaining([`#procedure=${id(20)}&cause=needed_lookup`, `#procedure=${id(20)}&handed_off=true`]));
    expect(rowOf('Late delivery')).not.toHaveTextContent('handed to a person');
  });

  it('says a procedure with fewer than 10 scored is too few to judge', () => {
    report();
    const few = rowOf('Change of address');
    expect(few).toHaveTextContent('Too few to judge');
    expect(few).not.toHaveTextContent('%');
  });

  it('keeps a row AI could not choose for to three short words, so the subject keeps its room', () => {
    report({ rows: { items: [{ conversation_id: id(31), number: 17, subject: 'Question about my order', tags: [], state: 'failed', procedure: null, handed_off: false, score: null, cause: null,
      similarity: null, replay_at: '2026-12-24T10:00:00Z', error_code: 'procedure_pick_failed' }], total: 1, next_before: null } });
    expect(within(screen.getByText('Question about my order').closest('tr, li') as HTMLElement).getByText('Could not choose')).toBeInTheDocument();
    expect(screen.queryByText(/AI could not choose a procedure/)).not.toBeInTheDocument();
  });

  it('judges a procedure from the tenth scored conversation', () => {
    report({ run: run({ by_procedure: [tally({ chosen: 10, scored: 10, close: 6, partly: 3, off: 1 })] }) });
    expect(rowOf('Refund request')).toHaveTextContent('60%');
    expect(rowOf('Refund request')).not.toHaveTextContent('Too few to judge');
  });

  it('ends with the conversations no procedure fitted and those it could not choose for', () => {
    report();
    expect(rowOf('No procedure fit')).toHaveTextContent('Not written or scored');
    expect(within(rowOf('No procedure fit')).getByRole('link', { name: '82' })).toHaveAttribute('href', '#procedure=none');
    expect(rowOf('Could not choose')).toHaveTextContent('Not counted above');
    expect(within(rowOf('Could not choose')).getByRole('link', { name: '2' })).toHaveAttribute('href', '#procedure=failed');
    expect(within(card()).getByRole('link', { name: 'Make it live in Procedures' })).toHaveAttribute('href', '/settings/ai#procedures');
  });

  it('says nothing was looked up, and which procedures changed since', () => {
    report({ changed: [{ name: 'Refund request', tried: 4, newest: 5 }] });
    expect(screen.getByText('Nothing was looked up in this try.')).toBeInTheDocument();
    expect(screen.getByText('Refund request changed since: this run tried version 4, the newest is version 5.')).toBeInTheDocument();
  });

  it('offers no run again, and counts the ones no procedure fitted as replayed', () => {
    report();
    expect(screen.queryByRole('button', { name: 'Run again' })).not.toBeInTheDocument();
    expect(screen.getByText('114 of 200 scored')).toBeInTheDocument();
  });

  it('filters the conversations by procedure, with a chip, and says a row no procedure fitted', () => {
    const rows: BacktestRowPage = { total: 1, next_before: null, items: [{ conversation_id: id(30), number: 12, subject: 'Where is my parcel', tags: [], state: 'no_procedure',
      procedure: null, handed_off: false, score: null, cause: null, similarity: null, replay_at: '2026-12-01T00:00:00Z', error_code: null }] };
    const props = report({ rows, filter: { procedure: 'none' } });
    const list = screen.getByRole('region', { name: 'Conversations' });
    expect(within(list).getByRole('button', { name: 'Remove Procedure: No procedure fit' })).toBeInTheDocument();
    expect(within(list).getByText('Where is my parcel').closest('li')).toHaveTextContent('No procedure fit');
    fireEvent.change(within(list).getByRole('combobox', { name: 'Procedure' }), { target: { value: id(21) } });
    expect(props.onFilter).toHaveBeenCalledWith({ procedure: id(21) });
  });

  it('shows the handed-over filter as a chip that can be taken away', () => {
    const props = report({ rows: { items: [], total: 0, next_before: null }, filter: { procedure: id(20), handed_off: true } });
    fireEvent.click(screen.getByRole('button', { name: 'Remove Handed to a person: Yes' }));
    expect(props.onFilter).toHaveBeenCalledWith({ procedure: id(20) });
  });
});

describe('an ordinary backtest that used live procedures', () => {
  it('keeps By tag and adds By procedure under it, without the closing line', () => {
    report({ run: run({ purpose: 'backtest', counts: { sampled: 200, drafted: 198, scored: 198, failed: 2, pending: 0, removed: 0, sorted: 0, sort_size: 0, sort_pending: 0, no_procedure: 0, pick_failed: 0 } }) });
    const headings = screen.getAllByRole('heading', { level: 2 }).map((item) => item.textContent);
    expect(headings.indexOf('By procedure')).toBeGreaterThan(headings.indexOf('By tag'));
    expect(card()).not.toHaveTextContent('AI found a procedure');
    expect(within(card()).queryByRole('link', { name: 'Make it live in Procedures' })).not.toBeInTheDocument();
    expect(screen.queryByText('Nothing was looked up in this try.')).not.toBeInTheDocument();
  });

  it('shows no card when it used none', () => {
    report({ run: run({ purpose: 'backtest', procedures: [], by_procedure: [] }) });
    expect(screen.queryByRole('region', { name: 'By procedure' })).not.toBeInTheDocument();
  });
});

describe('conversations a try leaves out', () => {
  it('names the procedure that was written from them when one is tried', () => {
    report({ run: run({ procedure_sources_left_out: 8, procedures: [{ id: id(20), name: 'Refund request', version: 4 }] }) });
    expect(screen.getByText('The 8 conversations Refund request was written from are left out.')).toBeInTheDocument();
  });

  it('says it for several procedures without naming one', () => {
    report({ run: run({ procedure_sources_left_out: 14 }) });
    expect(screen.getByText('The 14 conversations the procedures tried were written from are left out.')).toBeInTheDocument();
  });

  it('says nothing when none were left out', () => {
    report();
    expect(screen.queryByText(/written from/)).not.toBeInTheDocument();
  });
});
