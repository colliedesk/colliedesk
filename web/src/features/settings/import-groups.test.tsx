import { fireEvent, render, screen, within } from '@testing-library/react';
import { expect, test } from 'vitest';
import type { TicketGroupsReport } from '../../api/imports';
import { ImportGroupsPreview, ImportGroupsReport } from './import-groups';

const cells = (row: HTMLElement) => within(row).getAllByRole('cell').map((cell) => cell.textContent);
const group = (name: string, extra: Partial<TicketGroupsReport['groups'][number]> = {}): TicketGroupsReport['groups'][number] => ({
  external_id: name, name, group_id: '00000000-0000-4000-8000-000000000101', created: true, tickets_source: 10, tickets_imported: 10, kept_changed_here: 0,
  members_source: 0, members_in: 0, members_waiting: 0, members_removed_here: 0, note: '', ...extra,
});

test('the preview lists the groups and their people, ten before Show all', () => {
  render(<ImportGroupsPreview groups={Array.from({ length: 14 }, (_, index) => ({ name: `Region ${index + 1}`, members: index }))} refused={false} />);
  expect(screen.getByRole('heading', { name: '14 groups come across, with their people' })).toBeInTheDocument();
  expect(screen.getAllByRole('row')).toHaveLength(11);
  fireEvent.click(screen.getByRole('button', { name: 'Show all 14' }));
  expect(screen.getAllByRole('row')).toHaveLength(15);
  expect(cells(screen.getByRole('row', { name: /Region 14/ }))).toEqual(['13']);
});

test('one group reads as one, none shows nothing, and a refused key says what it means', () => {
  const view = render(<ImportGroupsPreview groups={[{ name: 'Billing', members: 3 }]} refused={false} />);
  expect(screen.getByRole('heading', { name: '1 group comes across, with its people' })).toBeInTheDocument();
  view.rerender(<ImportGroupsPreview groups={[]} refused={false} />);
  expect(view.container).toBeEmptyDOMElement();
  view.rerender(<ImportGroupsPreview refused />);
  expect(view.container).toHaveTextContent('This key cannot read groups. Each ticket keeps its group’s number, but no group is made here. To bring groups across, start again with the key of a Freshdesk admin.');
});

test('one ticket changed here reads as one', () => {
  render(<ImportGroupsReport report={{ groups: [group('Billing', { kept_changed_here: 1 })], missing_at_source: [] }} />);
  expect(screen.getByRole('rowheader')).toHaveTextContent('1 ticket changed here since, kept');
});

test('the report says what happened to each group, marks a shortfall and names the ones gone at Freshdesk', () => {
  render(<ImportGroupsReport report={{ groups: [
    group('Billing', { created: false, members_source: 8, members_in: 6, members_waiting: 2, members_removed_here: 1, kept_changed_here: 12, tickets_source: 1204, tickets_imported: 1192, note: 'Freshdesk calls it "Money".' }),
    group('Technical'), group('No room', { group_id: null, created: false, tickets_imported: 0 }),
  ], missing_at_source: [{ external_id: '4300121', tickets: 41 }] }} />);
  expect(screen.getByRole('heading', { name: 'Groups' })).toBeInTheDocument();
  const billing = screen.getByRole('row', { name: /Billing/ });
  expect(within(billing).getByRole('rowheader')).toHaveTextContent('BillingAdded to your group with this name · 6 of 8 people in it · 2 waiting to join · 1 removed here, kept out · 12 tickets changed here since, kept · Freshdesk calls it "Money".');
  expect(cells(billing)).toEqual(['1,204', '1,192']);
  expect(billing).toHaveAttribute('data-short', 'true');
  expect(screen.getByRole('row', { name: /Technical/ })).not.toHaveAttribute('data-short');
  expect(screen.getByRole('row', { name: /No room/ })).not.toHaveTextContent('Added to your group');
  expect(screen.getByRole('heading', { name: 'Groups Freshdesk no longer has' })).toBeInTheDocument();
  expect(screen.getByRole('listitem')).toHaveTextContent('Group 4300121: 41 tickets, kept on each conversation');
  expect(screen.getByRole('link', { name: 'Open groups' })).toHaveAttribute('href', '/settings/members?tab=groups');
});
