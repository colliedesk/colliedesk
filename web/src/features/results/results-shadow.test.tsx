import { fireEvent, render, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { ReactNode } from 'react';
import type { ResultsSnapshot } from '../../api/results';
import { ResultsShadow } from './results-shadow';

type Shadow = NonNullable<NonNullable<ResultsSnapshot['windows']['30d']['ai']>['shadow']>;

const id = '11111111-1111-4111-8111-111111111111';

function shadow(change: Partial<Shadow> = {}): Shadow {
  return { from: '2026-10-29T23:00:00Z', to: '2026-11-28T23:00:00Z', timezone: 'Europe/Berlin', measuring: true, eligible: 120, would_send: 41, right: 11, wrong: 3, unlabelled: 0,
    precision: 0.785, coverage: 0.342, days: [
      { date: '2026-11-26', eligible: 20, would_send: 5, right: 2, wrong: 0 },
      { date: '2026-11-27', eligible: 0, would_send: 0, right: 0, wrong: 0 },
      { date: '2026-11-28', eligible: 40, would_send: 12, right: 0, wrong: 0 },
    ], ...change };
}

function snapshot(month: Shadow | undefined, week: Shadow | undefined = month): ResultsSnapshot {
  const window = (s: Shadow | undefined) => ({
    created: { from: '2026-10-29T23:00:00Z', to: '2026-11-28T23:00:00Z' }, resolved_created: { from: '2026-10-29T23:00:00Z', to: '2026-11-28T23:00:00Z' }, available_on: null,
    first_response: { median_seconds: null, p90_seconds: null, answered: 0, waiting: 0 }, resolution: null, reopened: null,
    volume: { count: 0, from: '2026-10-29T23:00:00Z', days: 30, per_week: null }, handle: null,
    ai: { sent_unchanged: 0, sent_edited: 0, discarded: 0, conversations_sent_unchanged: 0, ...(s ? { shadow: s } : {}) },
  });
  return { id, computed_at: '2026-11-28T10:00:00Z', measured_at: '2026-11-28T10:00:00Z', windows: { '30d': window(month), '7d': window(week) } };
}

const link = ({ result, className, children }: { result: string; className?: string; children: ReactNode }) =>
  <a href={`/?status=all&result=${result}`} className={className}>{children}</a>;
const href = (metric: string, key = '30d') => `/?status=all&result=${id}:${key}.${metric}`;

describe('ResultsShadow', () => {
  it('says AI sends nothing and opens the conversations behind every number', () => {
    render(<ResultsShadow snapshot={snapshot(shadow())} window="30d" link={link} isAdmin />);
    expect(screen.getByRole('heading', { name: 'Would have sent by itself' })).toBeVisible();
    expect(screen.getByText('AI sends nothing: it only marks what it would have sent.')).toBeVisible();
    expect(screen.getByRole('button', { name: 'About Would have sent by itself' })).toHaveAccessibleDescription(/upper bound/);
    expect(screen.getByRole('link', { name: '78%' })).toHaveAttribute('href', href('ai_shadow_precision'));
    expect(screen.getByRole('link', { name: '11 right' })).toHaveAttribute('href', href('ai_shadow_right'));
    expect(screen.getByRole('link', { name: '3 wrong' })).toHaveAttribute('href', href('ai_shadow_wrong'));
    expect(screen.getByRole('link', { name: '0 no label' })).toHaveAttribute('href', href('ai_shadow_unlabelled'));
    expect(screen.getByRole('link', { name: '34%' })).toHaveAttribute('href', href('ai_shadow_would_send'));
    expect(screen.getByRole('link', { name: '41 of 120 customer emails' })).toHaveAttribute('href', href('ai_shadow_eligible'));
  });

  it('never rounds a wrong label away', () => {
    render(<ResultsShadow snapshot={snapshot(shadow({ right: 199, wrong: 1, precision: 0.995 }))} window="30d" link={link} isAdmin />);
    expect(screen.getByRole('link', { name: '99%' })).toBeVisible();
    expect(screen.queryByText('100%')).toBeNull();
  });

  it('shows the days newest first, in the workspace timezone, without days that had no automatic draft', () => {
    render(<ResultsShadow snapshot={snapshot(shadow())} window="30d" link={link} isAdmin />);
    const details = screen.getByText('By day').closest('details')!;
    expect(details).not.toHaveAttribute('open');
    fireEvent.click(screen.getByText('By day'));
    expect(within(details).getByText('Days in the workspace timezone, Europe/Berlin')).toBeInTheDocument();
    const rows = within(details).getAllByRole('row').slice(1).map((row) => row.textContent);
    expect(rows).toEqual(['Nov 2812 of 4030%–', 'Nov 265 of 2025%up to 100%']);
  });

  it('says what precision waits for below 5 labels', () => {
    render(<ResultsShadow snapshot={snapshot(shadow({ right: 2, wrong: 0, precision: null }))} window="30d" link={link} isAdmin />);
    const so = screen.getByRole('link', { name: '2 so far' });
    expect(so).toHaveAttribute('href', href('ai_shadow_precision'));
    expect(so.closest('p')).toHaveTextContent('Needs 5 labelled drafts · 2 so far');
  });

  it('tells an admin how to start and an agent who can, when no draft writes itself', () => {
    const none = shadow({ measuring: false, eligible: 0, would_send: 0, right: 0, wrong: 0, unlabelled: 0, precision: null, coverage: null, days: [] });
    const turnOn = <a href="/settings/ai">Turn on automatic drafts</a>;
    const { unmount } = render(<ResultsShadow snapshot={snapshot(none)} window="30d" link={link} isAdmin turnOn={turnOn} />);
    expect(screen.getByText(/No channel writes drafts by itself yet/)).toBeVisible();
    expect(screen.getByRole('link', { name: 'Turn on automatic drafts' })).toBeVisible();
    unmount();
    render(<ResultsShadow snapshot={snapshot(none)} window="30d" link={link} isAdmin={false} turnOn={turnOn} />);
    expect(screen.getByText(/An admin can turn this on in Settings → AI/)).toBeVisible();
    expect(screen.queryByRole('link', { name: 'Turn on automatic drafts' })).toBeNull();
  });

  it('says a window had no automatic draft, with no By day, and Calculating before the first numbers', () => {
    const empty = shadow({ eligible: 0, would_send: 0, right: 0, wrong: 0, unlabelled: 0, precision: null, coverage: null, days: [] });
    const { unmount } = render(<ResultsShadow snapshot={snapshot(shadow(), empty)} window="7d" link={link} isAdmin />);
    expect(screen.getAllByText('No automatic draft in this period')).toHaveLength(2);
    expect(screen.queryByText('By day')).toBeNull();
    unmount();
    render(<ResultsShadow window="30d" link={link} isAdmin />);
    expect(screen.getByText('Calculating…')).toBeVisible();
  });
});
