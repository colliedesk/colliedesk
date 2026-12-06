import { fireEvent, render, screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { ResultsReport, TagReport } from '../../api/results';
import { reportSchema, tagReportSchema } from '../../api/results';
import { ResultsTeam } from './results-team';
import type { ResultsTeamProps } from './results-team';
import { checkDays, daysOf, presetDays, presetOf, searchOf, teamRange } from './results-team-period';

const today = '2026-12-06';
const linh = '11111111-1111-4111-8111-111111111111';
const kenji = '22222222-2222-4222-8222-222222222222';
const grace = '33333333-3333-4333-8333-333333333333';
const billing = '44444444-4444-4444-8444-444444444444';
const refund = '55555555-5555-4555-8555-555555555555';
const H = 3600;

type Numbers = ResultsReport['total'];
const numbers = (created: number, answered: number, waiting: number, frt: [number, number] | null, resolved: number, ttr: [number, number] | null): Numbers => ({
  created, answered, waiting, resolved,
  first_response: { median_seconds: frt?.[0] ?? null, p90_seconds: frt?.[1] ?? null },
  resolution: { median_seconds: ttr?.[0] ?? null, p90_seconds: ttr?.[1] ?? null },
});

const period = {
  from: '2026-11-07', to: '2026-12-06', timezone: 'Europe/Berlin', starts_at: '2026-11-06T23:00:00Z', ends_at: '2026-12-06T23:00:00Z',
  resolved_from: '2026-11-06T23:00:00Z', updated_at: '2026-12-06T09:42:00Z', ready: true,
};

function report(overrides: Partial<ResultsReport> = {}): ResultsReport {
  return reportSchema.parse({
    ...period, group: 'agent',
    total: numbers(127, 101, 22, [58 * 60, 6 * H], 98, [16 * H, 3 * 24 * H]),
    by_agent: [
      { ...numbers(96, 92, 4, [38 * 60, 4 * H], 88, [9 * H, 2 * 24 * H]), agent: { id: linh, name: 'Linh Trần' }, active: true },
      { ...numbers(3, 3, 0, null, 2, null), agent: { id: kenji, name: 'Kenji Watanabe' }, active: false },
      { ...numbers(0, 0, 0, null, 0, null), agent: { id: grace, name: 'Grace Okafor' }, active: true },
      { ...numbers(28, 6, 18, [5 * H, 19 * H], 8, [2 * 24 * H, 5 * 24 * H]), agent: null, active: true },
    ],
    ...overrides,
  });
}

function tags(overrides: Partial<TagReport> = {}): TagReport {
  return tagReportSchema.parse({
    ...period, group: 'tag',
    by_tag: [
      { ...numbers(40, 38, 2, [H, 3 * H], 30, [10 * H, 30 * H]), tag: { id: billing, name: 'billing' } },
      { ...numbers(12, 12, 0, [2 * H, 4 * H], 11, [20 * H, 40 * H]), tag: { id: refund, name: '=SUM(1)' } },
      { ...numbers(60, 50, 10, [H, 2 * H], 50, [H, 2 * H]), tag: null },
    ],
    tags_total: 2,
    ...overrides,
  });
}

const link: ResultsTeamProps['link'] = ({ report: filter, className, children }) => <a href={`/?status=all&report=${filter}`} className={className}>{children}</a>;

function renderTeam(props: Partial<ResultsTeamProps> = {}) {
  const onDays = vi.fn();
  const onRetry = vi.fn();
  const onRetryTags = vi.fn();
  const view = render(<ResultsTeam report={report()} tags={tags()} onRetry={onRetry} onRetryTags={onRetryTags} days={presetDays('30d', today)} onDays={onDays} today={today}
    workspaceTimezone="Europe/Berlin" viewerTimezone="Europe/Berlin" link={link} {...props} />);
  return { onDays, onRetry, onRetryTags, ...view };
}

const card = () => screen.getByRole('region', { name: 'Team report' });
const href = (name: string | RegExp, within_ = card()) => within(within_).getByRole('link', { name }).getAttribute('href');

describe('the days of the team report', () => {
  it('works out each preset from today in the workspace and writes its days', () => {
    expect(presetDays('7d', today)).toEqual({ from: '2026-11-30', to: today });
    expect(presetDays('30d', today)).toEqual({ from: '2026-11-07', to: today });
    expect(presetDays('month', today)).toEqual({ from: '2026-12-01', to: today });
    expect(presetDays('last', today)).toEqual({ from: '2026-11-01', to: '2026-11-30' });
    expect(presetDays('last', '2026-03-15')).toEqual({ from: '2026-02-01', to: '2026-02-28' });
    expect(teamRange('2026-12-01', '2026-12-06')).toBe('Dec 1 – 6');
    expect(teamRange('2026-11-30', '2026-12-06')).toBe('Nov 30 – Dec 6');
    expect(teamRange('2025-12-20', '2026-01-05')).toBe('Dec 20, 2025 – Jan 5, 2026');
  });

  it('keeps a preset in the address by name, and finds it again from the days a link back carries', () => {
    expect(searchOf(presetDays('30d', today), today)).toEqual({});
    expect(searchOf(presetDays('last', today), today)).toEqual({ days: 'last' });
    expect(searchOf({ from: '2026-10-01', to: '2026-11-15' }, today)).toEqual({ from: '2026-10-01', to: '2026-11-15' });
    expect(presetOf({ from: '2026-11-30', to: today }, today)).toBe('7d');
    expect(daysOf({ days: 'month' }, today)).toEqual({ from: '2026-12-01', to: today });
    expect(daysOf({ from: '2026-02-30', to: '2026-03-01' }, today)).toEqual(presetDays('30d', today));
  });

  it('finds the first thing wrong with custom days, in the order a person fixes them', () => {
    expect(checkDays('', '2026-12-01', today)).toEqual({ field: 'from', kind: 'empty' });
    expect(checkDays('2026-12-01', '2026-11-01', today)).toEqual({ field: 'to', kind: 'order' });
    expect(checkDays('2026-12-01', '2026-12-07', today)).toEqual({ field: 'to', kind: 'future' });
    expect(checkDays('2025-12-05', today, today)).toEqual({ field: 'to', kind: 'long', days: 367 });
    expect(checkDays('2025-12-06', today, today)).toBeUndefined();
    // One day, From = To, is a period.
    expect(checkDays(today, today, today)).toBeUndefined();
  });
});

describe('ResultsTeam', () => {
  it('offers the presets with their days, apart from the rolling 30 / 7 day buttons', () => {
    const { onDays } = renderTeam();
    const select = within(card()).getByRole('combobox', { name: 'Team report days' });
    expect(within(select).getAllByRole('option').map((option) => option.textContent)).toEqual([
      '7 days · Nov 30 – Dec 6', '30 days · Nov 7 – Dec 6', 'This month · Dec 1 – 6', 'Last month · Nov 1 – 30', 'Custom days…']);
    expect(select).toHaveValue('30d');
    expect(within(card()).queryByRole('button', { name: /Last (7|30) days/ })).toBeNull();
    fireEvent.change(select, { target: { value: 'last' } });
    expect(onDays).toHaveBeenCalledWith({ from: '2026-11-01', to: '2026-11-30' });
  });

  it('shows custom days only on Show, and says the first thing wrong next to the field that is wrong', () => {
    const { onDays } = renderTeam();
    fireEvent.change(within(card()).getByRole('combobox', { name: 'Team report days' }), { target: { value: 'custom' } });
    const from = within(card()).getByLabelText('From');
    const to = within(card()).getByLabelText('To');
    expect(from).toHaveValue('2026-11-07');
    expect(to).toHaveAttribute('max', today);
    fireEvent.change(to, { target: { value: '2026-11-01' } });
    fireEvent.change(from, { target: { value: '2026-11-05' } });
    expect(onDays).not.toHaveBeenCalled();
    fireEvent.click(within(card()).getByRole('button', { name: 'Show' }));
    expect(screen.getByRole('alert')).toHaveTextContent('“To” is before “From”. Pick a later “To” date.');
    expect(to).toHaveAttribute('aria-invalid', 'true');
    expect(to).toHaveAccessibleDescription('“To” is before “From”. Pick a later “To” date.');
    expect(from).not.toHaveAttribute('aria-invalid');
    expect(onDays).not.toHaveBeenCalled();
    fireEvent.change(to, { target: { value: '2026-12-09' } });
    fireEvent.click(within(card()).getByRole('button', { name: 'Show' }));
    expect(screen.getByRole('alert')).toHaveTextContent('“To” can’t be after today, Dec 6.');
    fireEvent.change(to, { target: { value: '2026-11-15' } });
    fireEvent.keyDown(to, { key: 'Enter' });
    expect(onDays).toHaveBeenCalledWith({ from: '2026-11-05', to: '2026-11-15' });
  });

  it('shows one day when From and To are the same day', () => {
    const { onDays } = renderTeam();
    fireEvent.change(within(card()).getByRole('combobox', { name: 'Team report days' }), { target: { value: 'custom' } });
    fireEvent.change(within(card()).getByLabelText('From'), { target: { value: today } });
    fireEvent.change(within(card()).getByLabelText('To'), { target: { value: today } });
    fireEvent.click(within(card()).getByRole('button', { name: 'Show' }));
    expect(screen.queryByRole('alert')).toBeNull();
    expect(onDays).toHaveBeenCalledWith({ from: today, to: today });
  });

  it('names custom days in the select, and shows the server’s sentence when it refuses them', () => {
    renderTeam({ days: { from: '2026-10-01', to: '2026-11-15' }, daysRefused: 'from is after to. Pick other days.' });
    expect(within(card()).getByRole('combobox', { name: 'Team report days' })).toHaveValue('custom');
    expect(within(card()).getByRole('option', { name: 'Custom · Oct 1 – Nov 15' })).toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent('from is after to. Pick other days.');
  });

  it('names a preset again once today is known, after first drawing the days as Custom', () => {
    // Before the workspace's timezone is known, today may be another day: those days are no preset yet.
    const { rerender, onRetry } = renderTeam({ days: { from: '2026-11-30', to: today }, today: '2026-12-07' });
    expect(within(card()).getByRole('combobox', { name: 'Team report days' })).toHaveValue('custom');
    rerender(<ResultsTeam report={report()} tags={tags()} onRetry={onRetry} onRetryTags={() => {}} days={{ from: '2026-11-30', to: today }} onDays={() => {}} today={today}
      workspaceTimezone="Europe/Berlin" viewerTimezone="Europe/Berlin" link={link} />);
    expect(within(card()).getByRole('combobox', { name: 'Team report days' })).toHaveValue('7d');
    expect(within(card()).queryByLabelText('From')).toBeNull();
  });

  it('opens the conversations behind every count of the totals', () => {
    renderTeam();
    const span = '2026-11-07:2026-12-06';
    expect(href('127')).toBe(`/?status=all&report=created:${span}`);
    expect(href('58 min')).toBe(`/?status=all&report=answered:${span}`);
    expect(href('101 answered')).toBe(`/?status=all&report=answered:${span}`);
    expect(href('22 waiting')).toBe(`/?status=all&report=waiting:${span}`);
    expect(href('98')).toBe(`/?status=all&report=resolved:${span}`);
    expect(href('16 h')).toBe(`/?status=all&report=resolved:${span}`);
    expect(within(card()).getByText('90% within 6 h')).toBeInTheDocument();
    expect(within(card()).getByText('Of 98 resolved')).toBeInTheDocument();
  });

  it('says what a median still needs below 5 conversations', () => {
    renderTeam({ report: report({ total: numbers(4, 3, 1, null, 2, null) }) });
    expect(within(card()).getByText((_, element) => element?.tagName === 'P' && element.textContent === 'Needs 5 answered · 3 so far')).toBeInTheDocument();
    expect(href('3 so far')).toBe('/?status=all&report=answered:2026-11-07:2026-12-06');
    expect(within(card()).getByText((_, element) => element?.tagName === 'P' && element.textContent === 'Needs 5 resolved · 2 so far')).toBeInTheDocument();
  });

  it('lists every team member, the one who left marked, Unassigned last, and each count opens that row', () => {
    renderTeam();
    const table = within(card()).getByRole('table', { name: 'Team report by agent, Nov 7 – Dec 6' });
    const names = within(table).getAllByRole('rowheader').map((cell) => cell.textContent);
    expect(names).toEqual(['Linh Trần', 'Kenji Watanabe (removed)', 'Grace Okafor', 'Unassigned']);
    const linhRow = within(table).getByRole('row', { name: /Linh Trần/ });
    expect(href('Created 96', linhRow)).toBe(`/?status=all&report=created:2026-11-07:2026-12-06:agent:${linh}`);
    expect(href('Waiting 4', linhRow)).toBe(`/?status=all&report=waiting:2026-11-07:2026-12-06:agent:${linh}`);
    expect(href('Resolved 88', linhRow)).toBe(`/?status=all&report=resolved:2026-11-07:2026-12-06:agent:${linh}`);
    const unassigned = within(table).getByRole('row', { name: /Unassigned/ });
    expect(href('Created 28', unassigned)).toBe('/?status=all&report=created:2026-11-07:2026-12-06:unassigned');
    // Kenji has 3 answered: below 5, the time says what it needs; Grace has none: a dash.
    expect(within(within(table).getByRole('row', { name: /Kenji/ })).getAllByText('Not worked out yet: needs 5 answered conversations, 3 so far')).toHaveLength(2);
    expect(within(within(table).getByRole('row', { name: /Grace/ })).getAllByText('No value')).toHaveLength(4);
    expect(within(card()).getByRole('tab', { name: 'By agent 3' })).toHaveAttribute('aria-selected', 'true');
    expect(within(card()).getByText('Each conversation counts under the person assigned now.')).toBeInTheDocument();
  });

  it('sorts by a column, slowest or most first, keeps rows without a value and Unassigned last, and says how it sorted', () => {
    renderTeam();
    const status = within(card()).getAllByRole('status').find((node) => node.classList.contains('sr-only'))!;
    expect(status).toHaveTextContent('');
    const table = within(card()).getByRole('table');
    const waiting = within(table).getByRole('button', { name: 'Waiting' });
    waiting.focus();
    fireEvent.click(waiting);
    expect(within(table).getAllByRole('rowheader').map((cell) => cell.textContent)).toEqual(['Linh Trần', 'Grace Okafor', 'Kenji Watanabe (removed)', 'Unassigned']);
    expect(waiting.closest('th')).toHaveAttribute('aria-sort', 'descending');
    expect(status).toHaveTextContent('Sorted by Waiting, most first');
    fireEvent.click(waiting);
    expect(waiting.closest('th')).toHaveAttribute('aria-sort', 'ascending');
    expect(status).toHaveTextContent('Sorted by Waiting, fewest first');
    // The head is not drawn anew, so focus stays on the button pressed.
    expect(waiting).toHaveFocus();
    expect(within(table).getByRole('button', { name: 'Waiting' })).toBe(waiting);
    fireEvent.click(within(table).getAllByRole('button', { name: /^90%\s?within$/ })[0]);
    expect(within(table).getAllByRole('rowheader').map((cell) => cell.textContent)).toEqual(['Linh Trần', 'Grace Okafor', 'Kenji Watanabe (removed)', 'Unassigned']);
    expect(status).toHaveTextContent('Sorted by First response 90% within, slowest first');
    fireEvent.change(within(card()).getByRole('combobox', { name: 'Sort rows' }), { target: { value: 'name' } });
    expect(within(table).getAllByRole('rowheader').map((cell) => cell.textContent)).toEqual(['Grace Okafor', 'Kenji Watanabe (removed)', 'Linh Trần', 'Unassigned']);
  });

  it('switches to tags: No tag last, a note that tags do not add up, and the rest in the CSV past the cap', () => {
    renderTeam({ tags: tags({ tags_total: 340 }) });
    fireEvent.click(within(card()).getByRole('tab', { name: 'By tag 340' }));
    const table = within(card()).getByRole('table', { name: 'Team report by tag, Nov 7 – Dec 6' });
    expect(within(table).getAllByRole('rowheader').map((cell) => cell.textContent)).toEqual(['#billing', '#=SUM(1)', 'No tag']);
    expect(href('Created 60', within(table).getByRole('row', { name: /No tag/ }))).toBe('/?status=all&report=created:2026-11-07:2026-12-06:untagged');
    expect(href('Created 40', within(table).getByRole('row', { name: /billing/ }))).toBe(`/?status=all&report=created:2026-11-07:2026-12-06:tag:${billing}`);
    expect(within(card()).getByText('A conversation counts under each of its tags.')).toBeInTheDocument();
    expect(within(card()).getByText(/Showing 2 of 340 tags/)).toBeInTheDocument();
    expect(href('Download CSV for all')).toBe('/api/v1/results/report/export.csv?from=2026-11-07&to=2026-12-06');
  });

  it('downloads the CSV of the days on screen, says when the numbers were updated and in which timezone the days are', () => {
    renderTeam({ days: presetDays('last', today), viewerTimezone: 'Asia/Ho_Chi_Minh' });
    const csv = within(card()).getByRole('link', { name: 'Download CSV' });
    expect(csv).toHaveAttribute('href', '/api/v1/results/report/export.csv?from=2026-11-01&to=2026-11-30');
    expect(csv).toHaveAttribute('download');
    expect(within(card()).getByText('Updated 16:42')).toBeInTheDocument();
    expect(within(card()).getByText('Days in Europe/Berlin')).toBeInTheDocument();
  });

  it('leaves the timezone out when it is the viewer’s own', () => {
    renderTeam();
    expect(within(card()).queryByText(/Days in/)).toBeNull();
    expect(within(card()).getByText('Updated 10:42')).toBeInTheDocument();
  });

  it('says from when resolutions count when status history starts inside the days', () => {
    renderTeam({ report: report({ resolved_from: '2026-11-11T23:00:00Z' }) });
    expect(within(card()).getByText('Resolutions counted from Nov 12: status history starts then.')).toBeInTheDocument();
  });

  it('while the history is counted the first time, says so, offers no CSV, and updates by itself', () => {
    renderTeam({ report: report({ ready: false, updated_at: null }) });
    expect(within(card()).getByRole('status')).toHaveTextContent('Counting your history');
    expect(within(card()).getByText('This page updates by itself.')).toBeInTheDocument();
    expect(within(card()).queryByRole('link', { name: 'Download CSV' })).toBeNull();
    expect(within(card()).queryByText(/^Updated \d/)).toBeNull();
  });

  it('shows days with nothing in them and offers other days and a channel', () => {
    const { onDays } = renderTeam({ days: presetDays('7d', today), report: report({ from: '2026-11-30', total: numbers(0, 0, 0, null, 0, null) }), connect: <a href="/settings/channels">Connect a channel</a> });
    expect(within(card()).getByRole('heading', { name: 'No conversations on these days' })).toBeInTheDocument();
    expect(within(card()).getByText('Nothing was created or resolved from Nov 30 to Dec 6.')).toBeInTheDocument();
    expect(within(card()).getByRole('link', { name: 'Connect a channel' })).toBeInTheDocument();
    fireEvent.click(within(card()).getByRole('button', { name: 'Show 30 days' }));
    expect(onDays).toHaveBeenCalledWith(presetDays('30d', today));
  });

  it('shows a skeleton while loading and a way to try again when loading failed', () => {
    const { rerender, onRetry } = renderTeam({ report: undefined });
    expect(within(card()).getByRole('status')).toHaveTextContent('Loading the team report…');
    expect(within(card()).getByRole('combobox', { name: 'Team report days' })).toBeEnabled();
    rerender(<ResultsTeam onRetry={onRetry} onRetryTags={() => {}} failed days={presetDays('30d', today)} onDays={() => {}} today={today} workspaceTimezone="UTC" viewerTimezone="UTC" link={link} />);
    expect(within(card()).getByRole('alert')).toHaveTextContent('The team report did not load');
    fireEvent.click(within(card()).getByRole('button', { name: 'Try again' }));
    expect(onRetry).toHaveBeenCalled();
  });

  it('keeps the numbers shown while other days load', () => {
    renderTeam({ busy: true });
    expect(card()).toHaveAttribute('aria-busy', 'true');
    expect(href('127')).toContain('created');
  });
  it('shows the team members while the tags still load, then the tags in their own tab', () => {
    const { rerender, onRetry, onRetryTags } = renderTeam({ tags: undefined });
    expect(within(card()).getByRole('table', { name: /^Team report by agent/ })).toBeInTheDocument();
    expect(card()).not.toHaveAttribute('aria-busy');
    fireEvent.click(within(card()).getByRole('tab', { name: 'By tag' }));
    const panel = within(card()).getByRole('tabpanel', { name: 'By tag' });
    expect(within(panel).getByRole('status')).toHaveTextContent('Loading the tags…');
    expect(within(card()).queryByRole('table')).toBeNull();
    expect(href('127')).toContain('created');
    rerender(<ResultsTeam report={report()} tags={tags()} onRetry={onRetry} onRetryTags={onRetryTags} days={presetDays('30d', today)} onDays={() => {}} today={today}
      workspaceTimezone="Europe/Berlin" viewerTimezone="Europe/Berlin" link={link} />);
    expect(within(card()).getByRole('tab', { name: 'By tag 2', selected: true })).toBeInTheDocument();
    expect(within(card()).getByRole('table', { name: /^Team report by tag/ })).toBeInTheDocument();
  });

  it('when only the tags fail, keeps the team members and tries the tags again on their own', () => {
    const { onRetry, onRetryTags } = renderTeam({ tags: undefined, tagsFailed: true });
    expect(within(card()).getByRole('table', { name: /^Team report by agent/ })).toBeInTheDocument();
    expect(within(card()).queryByRole('alert')).toBeNull();
    fireEvent.click(within(card()).getByRole('tab', { name: 'By tag' }));
    const panel = within(card()).getByRole('tabpanel', { name: 'By tag' });
    expect(within(panel).getByRole('alert')).toHaveTextContent('The tags did not load');
    fireEvent.click(within(panel).getByRole('button', { name: 'Try again' }));
    expect(onRetryTags).toHaveBeenCalled();
    expect(onRetry).not.toHaveBeenCalled();
  });

  it('keeps the last tags shown while other days load, each opening the days it counts', () => {
    renderTeam({ report: report({ from: '2026-11-30' }), tags: tags(), tagsBusy: true, days: presetDays('7d', today) });
    fireEvent.click(within(card()).getByRole('tab', { name: 'By tag 2' }));
    expect(card()).toHaveAttribute('aria-busy', 'true');
    const table = within(card()).getByRole('table', { name: /^Team report by tag/ });
    expect(href('Created 40', within(table).getByRole('row', { name: /billing/ }))).toBe(`/?status=all&report=created:2026-11-07:2026-12-06:tag:${billing}`);
  });

  it('counts the tags as still loading while their history is counted', () => {
    renderTeam({ tags: tags({ ready: false, updated_at: null }) });
    fireEvent.click(within(card()).getByRole('tab', { name: 'By tag' }));
    expect(within(within(card()).getByRole('tabpanel', { name: 'By tag' })).getByRole('status')).toHaveTextContent('Loading the tags…');
  });
});
