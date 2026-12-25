import { render, screen, within } from '@testing-library/react';
import { expect, test } from 'vitest';
import type { ResultsSatisfaction as Rating, ResultsSnapshot } from '../../api/results';
import { ResultsSatisfaction } from './results-satisfaction';
import type { NumberLink } from './results-rows';

// The Customer satisfaction card of Reports (docs/user/results.md): every number opens the conversations it counts.
const link: NumberLink = ({ result, className, children }) => <a href={`/?result=${result}`} className={className}>{children}</a>;
const created = { from: '2026-10-31T00:00:00Z', to: '2026-11-30T00:00:00Z' };
const snapshot = (satisfaction: Rating | null) => ({ id: 'snap', windows: { '30d': { created, satisfaction }, '7d': { created, satisfaction } } }) as unknown as ResultsSnapshot;
const on = { enabled: true, sends: true, blocked_reason: null, delay_minutes: 60, link_days: 30, repeat_days: 7 };
const long = 'Bartholomew Okonkwo-Fitzgerald de la Cruz-Villanueva';
const rated: Rating = { asked: 611, rated: 282, good: 233, bad: 49, rate: 0.826, response_rate: 0.461, by_agent: [
  { agent: { id: '11111111-1111-4111-8111-111111111111', name: long }, active: true, asked: 300, rated: 142, good: 128, bad: 14, rate: 0.901 },
  { agent: { id: '22222222-2222-4222-8222-222222222222', name: 'Sam Rivera' }, active: false, asked: 9, rated: 3, good: 2, bad: 1, rate: null },
  { agent: { id: '33333333-3333-4333-8333-333333333333', name: 'Never answered' }, active: true, asked: 4, rated: 0, good: 0, bad: 0, rate: null },
  { agent: null, active: true, asked: 20, rated: 10, good: 7, bad: 3, rate: 0.7 },
] };
const card = () => screen.getByRole('region', { name: 'Customer satisfaction' });

test('the totals and each agent open their conversations; a removed agent keeps the name, Unassigned is last, fewer than 5 say so', () => {
  render(<ResultsSatisfaction snapshot={snapshot(rated)} window="30d" timezone="UTC" link={link} settings={on} />);
  const box = within(card());
  expect(box.getByText('Sent Oct 31 – Nov 30, 2026')).toBeInTheDocument();
  expect(box.getByRole('link', { name: '82%' })).toHaveAttribute('href', '/?result=snap:30d.satisfaction_rated');
  expect(box.getByRole('link', { name: '233 good' })).toHaveAttribute('href', '/?result=snap:30d.satisfaction_good');
  expect(box.getByRole('link', { name: '46%' })).toHaveAttribute('href', '/?result=snap:30d.satisfaction_rated');
  expect(box.getByRole('link', { name: '282 of 611 asked' })).toHaveAttribute('href', '/?result=snap:30d.satisfaction_asked');
  expect(box.getByRole('link', { name: '49' })).toHaveAttribute('href', '/?result=snap:30d.satisfaction_bad');
  const rows = within(box.getByRole('table', { name: 'Ratings by agent' })).getAllByRole('row').slice(1);
  expect(rows.map((row) => within(row).getByRole('rowheader').textContent)).toEqual([long, 'Sam Rivera (removed)', 'Unassigned']);
  expect(within(rows[0]).getByRole('link', { name: '14' })).toHaveAttribute('href', '/?result=snap:30d.satisfaction_bad.11111111-1111-4111-8111-111111111111');
  expect(within(rows[0]).getByText('90%')).toBeInTheDocument();
  expect(within(rows[1]).getByText('Not worked out yet: needs 5 ratings, 3 so far')).toBeInTheDocument();
  expect(within(rows[2]).getByRole('link', { name: '7' })).toHaveAttribute('href', '/?result=snap:30d.satisfaction_good.unassigned');
});

test('below 5 ratings Rated good is not worked out; sent with no answer says no ratings yet', () => {
  render(<ResultsSatisfaction snapshot={snapshot({ asked: 9, rated: 0, good: 0, bad: 0, rate: null, response_rate: 0, by_agent: [] })} window="7d" timezone="UTC" link={link} settings={on} />);
  const box = within(card());
  expect(box.getAllByText('No value yet')).toHaveLength(1);
  expect(box.getByRole('link', { name: '0 so far' })).toHaveAttribute('href', '/?result=snap:7d.satisfaction_rated');
  expect(box.getByText(/Needs 5 ratings/)).toBeInTheDocument();
  expect(box.getByRole('link', { name: '0%' })).toBeInTheDocument();
  expect(box.getByText('No ratings yet.')).toBeInTheDocument();
});

test('none sent in the window, turned off, and blocked each say so; the Settings link is only for who may change it', () => {
  const { rerender } = render(<ResultsSatisfaction snapshot={snapshot(null)} window="7d" timezone="UTC" link={link} settings={on} />);
  expect(within(card()).getByText('No rating request went out in these 7 days.')).toBeInTheDocument();
  const settingsLink = (children: string) => <a href="/settings/general#satisfaction-heading">{children}</a>;
  rerender(<ResultsSatisfaction snapshot={snapshot(rated)} window="30d" timezone="UTC" link={link} settings={{ ...on, enabled: false }} settingsLink={settingsLink} />);
  expect(within(card()).getByText(/Ratings are off\./)).toBeInTheDocument();
  expect(within(card()).getByRole('link', { name: 'Turn on in Settings' })).toHaveAttribute('href', '/settings/general#satisfaction-heading');
  expect(within(card()).queryByText('Rated good')).not.toBeInTheDocument();
  rerender(<ResultsSatisfaction snapshot={snapshot(rated)} window="30d" timezone="UTC" link={link} settings={{ ...on, sends: false, blocked_reason: 'no_email_channel' }} />);
  expect(within(card()).getByText('Nothing is sent: connect an email channel first.')).toBeInTheDocument();
  expect(within(card()).queryByRole('link', { name: 'Fix in Settings' })).not.toBeInTheDocument();
  expect(within(card()).getByRole('link', { name: '82%' })).toBeInTheDocument();
});

test('a share link shows the totals only, with no names and no Settings', () => {
  render(<ResultsSatisfaction snapshot={snapshot({ ...rated, by_agent: [] })} window="30d" timezone="UTC" link={link} shared />);
  expect(within(card()).getByText('Rated good')).toBeInTheDocument();
  expect(screen.queryByRole('table')).not.toBeInTheDocument();
  expect(screen.queryByText('No ratings yet.')).not.toBeInTheDocument();
});
