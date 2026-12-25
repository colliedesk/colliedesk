import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { beforeEach, expect, test, vi } from 'vitest';
import { ResultsTime } from './results-time';

const get = vi.hoisted(() => vi.fn());
vi.mock('../../api/time-report', async (original) => ({ ...await original<typeof import('../../api/time-report')>(), timeReportApi: { get } }));

const row = (company: string | null, minutes: number, entries = 1) => ({ company, minutes, billable_minutes: minutes, entries, conversations: 1 });
const report = (companies: ReturnType<typeof row>[], total = row(null, companies.reduce((sum, one) => sum + one.minutes, 0), companies.reduce((sum, one) => sum + one.entries, 0)), companies_total = companies.length) =>
  ({ from: '2026-11-25', to: '2026-12-24', timezone: 'Asia/Ho_Chi_Minh', total: { minutes: total.minutes, billable_minutes: total.billable_minutes, entries: total.entries, conversations: 4 }, companies, companies_total });
const onChangeDays = vi.fn();
const draw = () => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
  <ResultsTime days={{ from: '2026-11-25', to: '2026-12-24' }} workspaceTimezone="Asia/Ho_Chi_Minh" viewerTimezone="UTC" onChangeDays={onChangeDays} />
</QueryClientProvider>);

beforeEach(() => { get.mockReset(); onChangeDays.mockReset(); });

test('a row per company, those without one last, each with its own file, and the server’s total', async () => {
  get.mockResolvedValue(report([row('Northwind & Co', 90), row(null, 30)]));
  draw();
  const table = await screen.findByRole('table', { name: /^Time by company, / });
  expect(within(table).getByRole('row', { name: /^Northwind & Co/ })).toHaveTextContent('1 h 30 min');
  const rows = within(table).getAllByRole('row');
  expect(rows[rows.length - 2]).toHaveTextContent('No company');
  expect(rows[rows.length - 1]).toHaveTextContent('Total');
  expect(rows[rows.length - 1]).toHaveTextContent('2 h');
  expect(screen.getByRole('link', { name: 'Download CSV' })).toHaveAttribute('href', '/api/v1/time-entries/export.csv?from=2026-11-25&to=2026-12-24');
  expect(screen.getByRole('link', { name: 'Download CSV for Northwind & Co' })).toHaveAttribute('href', '/api/v1/time-entries/export.csv?from=2026-11-25&to=2026-12-24&company=Northwind%20%26%20Co');
  expect(screen.getByRole('link', { name: 'Download CSV for customers without a company' })).toHaveAttribute('href', '/api/v1/time-entries/export.csv?from=2026-11-25&to=2026-12-24&company=');
  expect(screen.getByText('Days in Asia/Ho_Chi_Minh')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Change days' }));
  expect(onChangeDays).toHaveBeenCalled();
});

test('ten companies show at first, with the one without a company and the total', async () => {
  get.mockResolvedValue(report([...Array.from({ length: 12 }, (_, n) => row(`Company ${n + 1}`, 100 - n)), row(null, 5)]));
  draw();
  const table = await screen.findByRole('table');
  expect(within(table).getAllByRole('row')).toHaveLength(13);
  fireEvent.click(screen.getByRole('button', { name: 'Show all 12 companies' }));
  expect(within(table).getAllByRole('row')).toHaveLength(15);
  expect(screen.getByRole('button', { name: 'Show fewer' })).toBeInTheDocument();
});

test('says how many companies the page leaves to the file', async () => {
  get.mockResolvedValue(report([row('Northwind', 90), row(null, 30)], undefined, 813));
  draw();
  expect(await screen.findByText('Showing 1 of 812 companies. The CSV has every one.')).toBeInTheDocument();
});

test('days without time say how to log some, and offer no file', async () => {
  get.mockResolvedValue(report([]));
  draw();
  expect(await screen.findByText(/No time logged on these days/)).toBeInTheDocument();
  expect(screen.queryByRole('link')).toBeNull();
  expect(screen.queryByRole('table')).toBeNull();
});

test('over 50,000 entries: no file for the whole period or for a company past it', async () => {
  get.mockResolvedValue(report([row('Big', 90, 60_000), row('Small', 30, 1204)]));
  draw();
  expect(await screen.findByText('These days hold 61,204 entries; one CSV holds 50,000. Pick fewer days, or download one company.')).toBeInTheDocument();
  expect(screen.queryByRole('link', { name: 'Download CSV' })).toBeNull();
  expect(screen.queryByRole('link', { name: 'Download CSV for Big' })).toBeNull();
  expect(screen.getByRole('link', { name: 'Download CSV for Small' })).toBeInTheDocument();
});

test('a report that does not load says so and can be tried again', async () => {
  get.mockRejectedValueOnce(new Error('API 500')).mockResolvedValue(report([row('Northwind', 90)]));
  draw();
  expect(await screen.findByRole('alert')).toHaveTextContent('Time by company did not load');
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(await screen.findByRole('table')).toBeInTheDocument();
});

test('while other days load, the rows stay and their files are still of the days shown', async () => {
  get.mockResolvedValueOnce(report([row('Northwind', 90)])).mockReturnValue(new Promise(() => {}));
  const client = new QueryClient();
  const card = (from: string) => <QueryClientProvider client={client}>
    <ResultsTime days={{ from, to: '2026-12-24' }} workspaceTimezone="UTC" viewerTimezone="UTC" onChangeDays={onChangeDays} /></QueryClientProvider>;
  const { rerender } = render(card('2026-11-25'));
  await screen.findByRole('table');
  rerender(card('2026-12-18'));
  expect(screen.getByRole('link', { name: 'Download CSV' })).toHaveAttribute('href', '/api/v1/time-entries/export.csv?from=2026-11-25&to=2026-12-24');
  expect(screen.getByRole('table').closest('section')).toHaveAttribute('aria-busy', 'true');
});
