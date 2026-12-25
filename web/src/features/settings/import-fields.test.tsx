import { fireEvent, render, screen, within } from '@testing-library/react';
import { expect, test } from 'vitest';
import type { TicketFieldPreview, TicketFieldsReport } from '../../api/imports';
import { ImportFieldsPreview, ImportFieldsReport } from './import-fields';

// What the Freshdesk import says about ticket fields (#443), before and after.
const field = (label: string, type: string, becomes: TicketFieldPreview['becomes'], required = false, group = ''): TicketFieldPreview => ({ label, group, type, becomes, required_on_close: required });
const fields = [field('Order number', 'custom_text', 'text', true), field('Product', 'custom_dropdown', 'dropdown'), field('Gift wrap', 'custom_checkbox', 'dropdown'),
  field('Country', 'nested_field', 'dropdown', false, 'Country'), field('State', 'nested_field', 'dropdown', false, 'Country'), field('City', 'nested_field', 'dropdown', false, 'Country'), field('Related asset', 'custom_asset', null)];

test('the preview lists what each field becomes, the levels of a dependent field as one row, and what fits none', () => {
  render(<ImportFieldsPreview fields={fields} refused={false} />);
  expect(screen.getByRole('heading', { name: '6 ticket fields come across, with their values' })).toBeInTheDocument();
  const rows = within(screen.getByRole('table')).getAllByRole('row').slice(1).map((row) => row.textContent);
  expect(rows).toEqual(['Order numberText · needed to resolve, as in FreshdeskText', 'ProductDropdownDropdown', 'Gift wrapDropdown with Yes and NoCheckbox', 'Country, State, City3 dropdowns, each on its ownDependent field']);
  expect(screen.getByText('1 fits no field here: Related asset. Its values are kept on each conversation, under the ticket number.')).toBeInTheDocument();
});

test('more than ten fields show ten and Show all', () => {
  render(<ImportFieldsPreview fields={Array.from({ length: 12 }, (_, at) => field(`Field ${at}`, 'custom_text', 'text'))} refused={false} />);
  expect(screen.getAllByRole('row')).toHaveLength(11);
  fireEvent.click(screen.getByRole('button', { name: 'Show all 12' }));
  expect(screen.getAllByRole('row')).toHaveLength(13);
});

test('a key that may not read the fields is told what that means; no field draws nothing', () => {
  const { rerender, container } = render(<ImportFieldsPreview refused />);
  expect(screen.getByText(/This key cannot read ticket fields/)).toBeInTheDocument();
  rerender(<ImportFieldsPreview fields={[]} refused={false} />);
  expect(container).toBeEmptyDOMElement();
});

test('the report compares each field, marks a short one, and lists what stayed on the conversation', () => {
  const report: TicketFieldsReport = {
    fields: [{ name: 'cf_order', label: 'Order number', group: '', type: 'custom_text', field_id: null, becomes: 'text', created: true, required_on_close: true, source: 1204, imported: 1204, kept_changed_here: 0, note: '' },
      { name: 'cf_product', label: 'Product', group: '', type: 'custom_dropdown', field_id: null, becomes: 'dropdown', created: true, required_on_close: false, source: 10, imported: 7, kept_changed_here: 3, note: '' }],
    not_mapped: [{ name: 'cf_asset', label: 'Related asset', type: 'custom_asset', tickets: 41, reason: 'not a single value' }],
  };
  render(<ImportFieldsReport report={report} />);
  expect(screen.getByRole('row', { name: /Order number/ })).not.toHaveAttribute('data-short');
  const short = screen.getByRole('row', { name: /Product/ });
  expect(short).toHaveAttribute('data-short', 'true');
  expect(short).toHaveTextContent('Dropdown · 3 changed here since, kept');
  expect(screen.getByRole('listitem')).toHaveTextContent('Related asset: 41 tickets, not a single value');
  expect(screen.getByRole('link', { name: 'Open conversation fields' })).toHaveAttribute('href', '/settings/fields');
});

test('a type this import does not know by name reads in words, never as the code Freshdesk uses', () => {
  render(<ImportFieldsPreview fields={[field('Delivery slot', 'custom_date_time', 'text'), field('Asset', 'custom_lookup', 'text'), field('Proof', 'custom_multi_file', 'text')]} refused={false} />);
  expect(within(screen.getByRole('table')).getAllByRole('row').slice(1).map((row) => row.lastElementChild!.textContent)).toEqual(['Date and time', 'Lookup', 'Multi file']);
});
