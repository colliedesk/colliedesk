import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { ReactNode } from 'react';
import type { ResultsSnapshot } from '../../api/results';
import { ResultsAuto } from './results-auto';
import { ResultsShadow } from './results-shadow';

type Auto = NonNullable<NonNullable<ResultsSnapshot['windows']['30d']['ai']>['auto_answer']>;
const id = '11111111-1111-4111-8111-111111111111';
const range = { from: '2026-10-29T23:00:00Z', to: '2026-11-28T23:00:00Z' };
const auto = (change: Partial<Auto> = {}): Auto => ({ ...range, timezone: 'Europe/Berlin', on: true, questions: 60, sent: 31, checked_right: 18, checked_wrong: 0, to_check: 13,
  precision: 1, days: [], ...change });
const shadow = { ...range, timezone: 'Europe/Berlin', measuring: true, eligible: 10, would_send: 4, right: 3, wrong: 0, unlabelled: 1, precision: null, coverage: 0.4, days: [] };
const snapshot = (a?: Auto): ResultsSnapshot => {
  const window = { created: range, resolved_created: range, available_on: null, first_response: { median_seconds: null, p90_seconds: null, answered: 0, waiting: 0 }, resolution: null,
    reopened: null, volume: { count: 0, from: range.from, days: 30, per_week: null }, handle: null,
    ai: { sent_unchanged: 0, sent_edited: 0, discarded: 0, conversations_sent_unchanged: 0, shadow, ...(a ? { auto_answer: a } : {}) } };
  return { id, computed_at: range.to, measured_at: range.to, windows: { '30d': window, '7d': window } };
};
const link = ({ result, className, children }: { result: string; className?: string; children: ReactNode }) => <a href={`/?status=all&result=${result}`} className={className}>{children}</a>;
const href = (metric: string) => `/?status=all&result=${id}:30d.${metric}`;

describe('ResultsAuto', () => {
  it('counts the replies AI sent and the share checked right, each opening its conversations', () => {
    render(<ResultsAuto snapshot={snapshot(auto())} window="30d" link={link} />);
    expect(screen.getByRole('heading', { name: 'AI answers by itself' })).toBeVisible();
    expect(screen.getByRole('button', { name: 'About AI answers by itself' })).toHaveAccessibleDescription(/not counted in your team’s first response time/);
    expect(screen.getByRole('link', { name: '31' })).toHaveAttribute('href', href('ai_auto_sent'));
    expect(screen.getByRole('link', { name: '100%' })).toHaveAttribute('href', href('ai_auto_checked_right'));
    expect(screen.getByRole('link', { name: '0 wrong' })).toHaveAttribute('href', href('ai_auto_checked_wrong'));
    expect(screen.getByRole('link', { name: '13 to check' })).toHaveAttribute('href', href('ai_auto_to_check'));
  });

  it('says AI sent nothing, and what the check share waits for below 5 checks', () => {
    render(<ResultsAuto snapshot={snapshot(auto({ sent: 0, checked_right: 2, precision: null, to_check: 0 }))} window="30d" link={link} />);
    expect(screen.getByText('AI sent nothing in this period')).toBeVisible();
    expect(screen.getByRole('link', { name: '2 so far' }).closest('p')).toHaveTextContent('Needs 5 checks · 2 so far');
  });

  it('is not drawn while Auto was never on, and the shadow line then says AI sends nothing', () => {
    const { container } = render(<ResultsAuto snapshot={snapshot(auto({ on: false, sent: 0 }))} window="30d" link={link} />);
    expect(container).toBeEmptyDOMElement();
    render(<ResultsShadow snapshot={snapshot()} window="30d" link={link} isAdmin />);
    expect(screen.getByText('AI sends nothing: it only marks what it would have sent.')).toBeVisible();
  });
});
