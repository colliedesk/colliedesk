import { render, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { ResultsSnapshot } from '../../api/results';
import { SinceStart } from './results-since';

type Since = NonNullable<NonNullable<NonNullable<NonNullable<ResultsSnapshot['windows']['30d']['ai']>['auto_answer']>['since_start']>>;
const row = (day: number, date: string, change: Partial<Since['days'][number]> = {}) => ({ day, date, questions: 20, confirmed: 11, awaiting: 4, needed_person: 5, coverage: 0.55,
  final: false, final_on: '2026-12-03', ...change });
const since = (change: Partial<Since> = {}): Since => ({ started_at: '2026-11-24T08:00:00Z', from: 'workspace', timezone: 'Europe/Berlin', day: 5, of: 7, target: 0.8,
  questions: 60, confirmed: 30, awaiting: 10, needed_person: 20, coverage: 0.5, days: [
    row(1, '2026-11-24', { final: false, final_on: '2026-12-01' }), row(2, '2026-11-25'), row(3, '2026-11-26'),
    row(4, '2026-11-27', { questions: 0, confirmed: 0, awaiting: 0, needed_person: 0, coverage: null }), row(5, '2026-11-28')], ...change });

describe('SinceStart', () => {
  it('says the day of 7 and the target, in the workspace timezone, one row a day with what is not final yet', () => {
    render(<SinceStart since={since()} />);
    expect(screen.getByText('Day 5 of 7 since you started · target 80%')).toBeVisible();
    expect(screen.getByText('Days in the workspace timezone, Europe/Berlin')).toBeVisible();
    const rows = within(screen.getByRole('list')).getAllByRole('listitem');
    expect(rows).toHaveLength(5);
    expect(rows[2]).toHaveTextContent('Day 3, November 26: 55% resolved by AI, 11 of 20; 4 awaiting confirmation; 5 needed a person; final on December 3.');
    expect(within(rows[2]).getByText('55% so far')).toBeInTheDocument();
    expect(within(rows[2]).getByText('11 resolved · 4 awaiting · 5 needed a person · final Dec 3')).toBeInTheDocument();
    expect(rows[3]).toHaveTextContent('Day 4 · Nov 27 · no customer email');
    expect(rows[3].querySelector('.results-since-bar')).toBeNull();
    expect(within(rows[4]).getByText('Day 5')).toHaveAttribute('data-today', 'true');
  });

  it('counts from the import when the workspace came from one', () => {
    render(<SinceStart since={since({ from: 'import', day: 2, days: [row(1, '2026-11-27'), row(2, '2026-11-28')] })} />);
    expect(screen.getByText('Day 2 of 7 since your import · target 80%')).toBeVisible();
  });

  it('on day 1 before any email says so, with no rows', () => {
    render(<SinceStart since={since({ day: 1, questions: 0, confirmed: 0, awaiting: 0, needed_person: 0, coverage: null,
      days: [row(1, '2026-11-28', { questions: 0, confirmed: 0, awaiting: 0, needed_person: 0, coverage: null })] })} />);
    expect(screen.getByText('Day 1 of 7 since you started · target 80%')).toBeVisible();
    expect(screen.getByText('No customer email yet today.')).toBeVisible();
    expect(screen.queryByRole('list')).toBeNull();
  });

  it('after day 7 shows the first 7 days and their total, final once every day is', () => {
    const days = Array.from({ length: 7 }, (_, index) => row(index + 1, `2026-11-${String(10 + index).padStart(2, '0')}`, { final: true, coverage: 0.74 }));
    render(<SinceStart since={since({ day: 12, questions: 137, confirmed: 102, awaiting: 0, needed_person: 35, coverage: 0.744, days })} />);
    expect(screen.getByText('Your first 7 days · target 80%')).toBeVisible();
    const total = screen.getByText('7 days').closest('li')!;
    expect(total).toHaveTextContent('74%');
    expect(total).toHaveTextContent('102 resolved · 0 awaiting · 35 needed a person · final');
  });
});
