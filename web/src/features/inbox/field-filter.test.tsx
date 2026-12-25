import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { useState } from 'react';
import { beforeEach, expect, test, vi } from 'vitest';
import type { ConversationField } from '../../api/conversation-fields';
import type { InboxQuery } from '../../lib/inbox-query';
import { InboxFilters } from './inbox-filters';

// Filtering the list by a team's own fields (#443), and the chip of each value.
const channelList = vi.hoisted(() => ({ listAll: vi.fn(async (): Promise<unknown> => ({ items: [], types: [] })) }));
vi.mock('../../api/channels', () => ({ channelsApi: channelList }));
const fields = vi.hoisted(() => ({ list: vi.fn() }));
vi.mock('../../api/conversation-fields', async (original) => ({ ...(await original<typeof import('../../api/conversation-fields')>()), fieldsApi: { list: fields.list } }));

const uuid = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
const field = (n: number, name: string, type: ConversationField['type'], options: ConversationField['options'] = [], archived = false): ConversationField => ({
  id: uuid(n), name, type, required_on_close: false, position: n, archived_at: archived ? '2026-12-01T00:00:00Z' : null, options, conversations: null, imported_from: null, updated_at: '2026-12-01T00:00:00Z',
});
const desk = { id: uuid(101), label: 'Standing desk', archived: false };
const lamp = { id: uuid(102), label: 'Desk lamp', archived: false };
const chair = { id: uuid(103), label: 'Chair', archived: true };
const product = field(1, 'Product', 'dropdown', [desk, lamp, chair]);
const order = field(2, 'Order number', 'text');
const amount = field(3, 'Amount refunded', 'number');
const delivered = field(4, 'Delivered on', 'date');
beforeEach(() => { fields.list.mockReset().mockResolvedValue({ items: [product, order, amount, delivered], limit: 100 }); });

const changed = vi.fn();
beforeEach(() => changed.mockReset());
function Harness({ initial = {} }: { initial?: InboxQuery }) {
  const [query, setQuery] = useState<InboxQuery>(initial);
  return <InboxFilters tags={[]} agents={[]} timezone="UTC" query={query} onChange={(next) => { setQuery(next); changed(next); }} />;
}
const openMenu = async () => {
  // The menu loads on its own chunk: it is opened once it is there.
  await screen.findByRole('checkbox', { name: 'Urgent' });
  fireEvent.click(screen.getByText('Filter'));
  return screen.getByRole('group', { name: 'Filter' });
};
const head = async (menu: HTMLElement, name: RegExp) => within(menu).findByRole('button', { name });
const open = async (menu: HTMLElement, name: RegExp) => fireEvent.click(await head(menu, name));
const tick = (menu: HTMLElement, name: string) => fireEvent.click(within(menu).getByRole('checkbox', { name }));
const last = () => (changed.mock.lastCall![0] as InboxQuery).field;
const chips = async () => (await screen.findByRole('list', { name: 'Active filters' })).querySelectorAll('li');
const chipTexts = async () => [...await chips()].map((chip) => chip.textContent);

test('each field is one closed row; a dropdown offers its options in use, Any value and Empty', async () => {
  render(<Harness />);
  const menu = await openMenu();
  const row = await head(menu, /^Product$/);
  expect(row).toHaveAttribute('aria-expanded', 'false');
  expect(menu).toHaveAttribute('tabindex', '-1');
  fireEvent.click(row);
  const body = within(menu).getByRole('group', { name: 'Product' });
  expect(within(body).queryByRole('checkbox', { name: /Chair/ })).toBeNull();
  tick(body, 'Standing desk');
  tick(body, 'Desk lamp');
  expect(last()).toBe(`${product.id}.${desk.id},${product.id}.${lamp.id}`);
  expect(within(menu).getByRole('button', { name: /Product/ })).toHaveTextContent('2 on');
  tick(body, 'Any value');
  expect(last()).toBe(`${product.id}.any`);
  tick(body, 'Empty');
  expect(last()).toBe(`${product.id}.none`);
});

test('a text value applies on Enter, encoded; its chip reads as typed and removing it takes it off', async () => {
  render(<Harness />);
  const menu = await openMenu();
  await open(menu, /^Order number$/);
  const box = within(menu).getByLabelText('Is exactly');
  fireEvent.change(box, { target: { value: ' A.1,2 ' } });
  fireEvent.keyDown(box, { key: 'Enter' });
  expect(last()).toBe(`${order.id}.is.A%2E1%2C2`);
  await waitFor(async () => expect(await chipTexts()).toEqual(['Order number: A.1,2']));
  fireEvent.click(screen.getByRole('button', { name: 'Remove filter Order number: A.1,2' }));
  expect(last()).toBeUndefined();
});

test('a number range applies when the box is left, is one chip, and a range the wrong way round is refused', async () => {
  render(<Harness />);
  const menu = await openMenu();
  await open(menu, /^Amount refunded$/);
  const from = within(menu).getByLabelText('From');
  const to = within(menu).getByLabelText('To');
  fireEvent.change(from, { target: { value: '50' } });
  fireEvent.blur(from);
  expect(last()).toBe(`${amount.id}.min.50`);
  fireEvent.change(to, { target: { value: '10' } });
  fireEvent.blur(to);
  expect(within(menu).getByRole('alert')).toHaveTextContent('From is more than To. Swap them.');
  expect(to).toHaveAttribute('aria-invalid', 'true');
  expect(last()).toBe(`${amount.id}.min.50`);
  fireEvent.change(to, { target: { value: '1,000' } });
  fireEvent.blur(to);
  expect(within(menu).getByRole('alert')).toHaveTextContent('Use digits and a dot, like 1249.50.');
  fireEvent.change(to, { target: { value: '1000' } });
  fireEvent.blur(to);
  expect(last()).toBe(`${amount.id}.min.50,${amount.id}.max.1000`);
  await waitFor(async () => expect(await chipTexts()).toEqual(['Amount refunded: 50 to 1000']));
  fireEvent.click(screen.getByRole('button', { name: 'Remove filter Amount refunded: 50 to 1000' }));
  expect(last()).toBeUndefined();
});

test('chips say empty, any value, dates, archived options, and a field that is gone', async () => {
  render(<Harness initial={{ field: [`${order.id}.none`, `${amount.id}.any`, `${delivered.id}.min.2026-12-01`, `${product.id}.${chair.id}`, `${uuid(99)}.${uuid(98)}`].join(',') }} />);
  await waitFor(async () => expect(await chipTexts()).toEqual([
    'Order number: empty', 'Amount refunded: any value', 'Delivered on: from Dec 1, 2026', 'Product: Chair (archived)', 'Deleted field: unknown value',
  ]));
  expect([...await chips()][0]).toHaveAttribute('title', 'Order number: empty');
});

test('a filtered field is open in the menu, and more than 8 fields get a search', async () => {
  const more = Array.from({ length: 6 }, (_, at) => field(20 + at, `Extra ${at}`, 'text'));
  fields.list.mockResolvedValue({ items: [product, order, amount, delivered, ...more, field(40, 'Old', 'text', [], true)], limit: 100 });
  render(<Harness initial={{ field: `${order.id}.any` }} />);
  const menu = await openMenu();
  expect(await head(menu, /Order number/)).toHaveAttribute('aria-expanded', 'true');
  expect(within(menu).queryByRole('button', { name: /Old/ })).toBeNull();
  fireEvent.change(within(menu).getByRole('searchbox', { name: 'Find a field' }), { target: { value: 'deliv' } });
  expect(within(menu).queryByRole('button', { name: /Order number/ })).toBeNull();
  expect(within(menu).getByRole('button', { name: /Delivered on/ })).toBeInTheDocument();
});

test('a workspace with no field has no Fields group', async () => {
  fields.list.mockResolvedValue({ items: [], limit: 100 });
  render(<Harness />);
  const menu = await openMenu();
  await waitFor(() => expect(fields.list).toHaveBeenCalled());
  expect(within(menu).queryByText('Fields')).toBeNull();
});

test('at 20 field choices the unticked ones are off and it says why; unticking one opens them again', async () => {
  const many = field(5, 'City', 'dropdown', Array.from({ length: 25 }, (_, at) => ({ id: uuid(200 + at), label: `City ${at}`, archived: false })));
  fields.list.mockResolvedValue({ items: [many, order], limit: 100 });
  render(<Harness initial={{ field: Array.from({ length: 20 }, (_, at) => `${many.id}.${uuid(200 + at)}`).join(',') }} />);
  const menu = await openMenu();
  await head(menu, /City/);
  const city = within(menu).getByRole('group', { name: 'City' });
  expect(within(menu).getByText('Up to 20 field choices. Untick one to add another.')).toBeInTheDocument();
  expect(within(city).getByRole('checkbox', { name: 'City 21' })).toBeDisabled();
  expect(within(city).getByRole('checkbox', { name: 'Empty' })).toBeDisabled();
  expect(within(city).getByRole('checkbox', { name: 'Any value' })).toBeEnabled();
  await open(menu, /Order number/);
  expect(within(menu).getByLabelText('Is exactly')).toBeDisabled();
  tick(city, 'City 0');
  expect(within(city).getByRole('checkbox', { name: 'City 21' })).toBeEnabled();
});
