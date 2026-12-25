import { render, screen } from '@testing-library/react';
import { expect, test } from 'vitest';
import type { SharedResults } from '../../../api/results';
import { HistoryShare } from './history-share';

const history: NonNullable<SharedResults['history']> = {
  source_name: 'Freshdesk', window: { from: '2026-09-22T00:00:00Z', to: '2026-12-21T00:00:00Z', days: 90 }, minutes: { value: 6 }, hours_a_month: 17.5,
  articles: { tickets_a_month: 82, hours_a_month: 8.2 }, drafts: { tickets_a_month: 186, hours_a_month: 9.3, close_percent: 62 },
  totals: { tickets: 1284, questions: 18, repeat_tickets: 412, drafts_ready: 11, articles_still_asked: null },
};

test('the shared card gives the totals and opens nothing', () => {
  render(<HistoryShare history={history} timezone="UTC" />);
  expect(screen.getByRole('heading', { name: 'About 17.5 hours a month off the team' })).toBeVisible();
  expect(screen.getByText('18, in 412 tickets')).toBeVisible();
  expect(screen.queryByText('Articles that exist, still asked')).toBeNull();
  expect(screen.queryByRole('link')).toBeNull();
});

test('with a part not measured and no minutes there is no total', () => {
  render(<HistoryShare history={{ ...history, hours_a_month: null, minutes: { value: null }, drafts: { tickets_a_month: null, hours_a_month: null, close_percent: null } }} timezone="UTC" />);
  expect(screen.getByRole('heading', { name: 'What the team’s own history shows' })).toBeVisible();
  expect(screen.getByText('No minutes yet')).toBeVisible();
  expect(screen.getByText('Not measured')).toBeVisible();
  expect(screen.queryByRole('rowheader', { name: 'Total' })).toBeNull();
});
