import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { useState } from 'react';
import { expect, test, vi } from 'vitest';
import { ConflictError } from '../../../api/client';
import type { ConversationField } from '../../../api/conversation-fields';
import { FieldsSection } from './fields-section';
import type { FieldsSectionProps } from './fields-section';

// Settings → Conversation fields (#443): every change has its way back and says what happened.
const uuid = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
const field = (n: number, name: string, more: Partial<ConversationField> = {}): ConversationField => ({
  id: uuid(n), name, type: 'text', required_on_close: false, position: n - 1, archived_at: null, options: [], conversations: 0, imported_from: null, updated_at: `2026-12-0${n}T00:00:00Z`, ...more,
});
const desk = { id: uuid(101), label: 'Standing desk', archived: false };
const lamp = { id: uuid(102), label: 'Desk lamp', archived: false };
const order = field(1, 'Order number', { required_on_close: true, conversations: 1204 });
const product = field(2, 'Product', { type: 'dropdown', options: [desk, lamp], imported_from: 'freshdesk' });
const old = field(3, 'Fax', { archived_at: '2026-12-02T00:00:00Z', conversations: 3 });

function draw(props: Partial<FieldsSectionProps> = {}, start = [order, product, old]) {
  const calls = { create: vi.fn(async (_value: unknown) => undefined), change: vi.fn(), remove: vi.fn(async () => undefined), show: vi.fn() };
  function Page() {
    const [fields, setFields] = useState(start);
    return <FieldsSection fields={fields} limit={100} canEdit onCreate={calls.create} onDelete={calls.remove} onReload={async () => undefined} onShow={calls.show}
      onChange={async (id, value) => {
        calls.change(id, value);
        const at = fields.find((each) => each.id === id)!;
        const stored = { ...at, name: value.name ?? at.name, archived_at: value.archived === undefined ? at.archived_at : value.archived ? '2026-12-20T00:00:00Z' : null, updated_at: '2026-12-20T00:00:00Z' };
        setFields(fields.map((each) => (each.id === id ? stored : each)));
        return stored;
      }} {...props} />;
  }
  render(<Page />);
  return calls;
}
const menu = (name: string, item: string) => {
  fireEvent.click(screen.getByRole('button', { name: `Actions for ${name}` }));
  fireEvent.click(screen.getByRole('menuitem', { name: item }));
};
const dialog = () => screen.getByRole('dialog');
const press = (name: string) => fireEvent.click(within(dialog()).getByRole('button', { name }));
const type = (label: string, value: string) => fireEvent.change(within(dialog()).getByLabelText(label), { target: { value } });

test('each row says what the field is and how many conversations hold it', () => {
  draw();
  expect(screen.getByText('2 fields')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Edit Order number' })).toHaveAccessibleDescription('Needed to resolve · Text 1,204 conversations');
  expect(screen.getByRole('button', { name: 'Edit Product' })).toHaveAccessibleDescription('Dropdown · 2 options · From Freshdesk Not used yet');
});

test('a person who may not change fields reads them', () => {
  draw({ canEdit: false });
  expect(screen.getByText('2 fields. Only admins can change them.')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /Edit|Add field|Actions/ })).toBeNull();
});

test('with no field yet: what they are for, Add field and the import', () => {
  draw({ importLink: <a href="/settings/data">Import from Freshdesk</a> }, []);
  expect(screen.getByRole('heading', { name: 'Keep the order number, product or date beside every conversation' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Add field' })).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Import from Freshdesk' })).toBeInTheDocument();
});

test('adding a dropdown: the words for what is missing, pasted lines become options, Enter never sends', async () => {
  const calls = draw();
  fireEvent.click(screen.getByRole('button', { name: 'Add field' }));
  press('Add field');
  expect(within(dialog()).getByText('A field needs a name.')).toBeInTheDocument();
  type('Name', 'product');
  press('Add field');
  expect(within(dialog()).getByText('There is already a field with this name.')).toBeInTheDocument();
  type('Name', 'Reason');
  fireEvent.click(within(dialog()).getByRole('radio', { name: /Dropdown/ }));
  press('Add field');
  expect(within(dialog()).getByText('Add at least one option.')).toBeInTheDocument();
  fireEvent.paste(within(dialog()).getByLabelText('Option 1'), { clipboardData: { getData: () => 'Battery\n\nPrice\nbattery' } });
  press('Add field');
  expect(within(dialog()).getByText('“battery” is in the list twice.')).toBeInTheDocument();
  type('Option 3', 'Late');
  fireEvent.keyDown(within(dialog()).getByLabelText('Option 3'), { key: 'Enter' });
  expect(within(dialog()).getByLabelText('Option 4')).toHaveFocus();
  expect(calls.create).not.toHaveBeenCalled();
  fireEvent.click(within(dialog()).getByRole('button', { name: 'Sort A to Z' }));
  fireEvent.click(within(dialog()).getByRole('checkbox', { name: /Needed to resolve/ }));
  press('Add field');
  await waitFor(() => expect(calls.create).toHaveBeenCalledWith({ name: 'Reason', type: 'dropdown', required_on_close: true, options: ['Battery', 'Late', 'Price'] }));
  expect(await screen.findByText('Added Reason. It is now on every conversation.')).toBeInTheDocument();
});

test('editing sends what changed with the version read; a saved option is archived, not removed', async () => {
  const calls = draw();
  fireEvent.click(screen.getByRole('button', { name: 'Edit Product' }));
  expect(within(dialog()).queryByRole('radio')).toBeNull();
  fireEvent.click(within(dialog()).getByRole('button', { name: 'Actions for Desk lamp' }));
  fireEvent.click(screen.getByRole('menuitem', { name: 'Archive' }));
  expect(within(dialog()).getByText('Conversations that have an archived option keep it.')).toBeInTheDocument();
  press('Save');
  await waitFor(() => expect(calls.change).toHaveBeenCalledWith(product.id, { updated_at: product.updated_at, options: [{ ...desk }, { ...lamp, archived: true }] }));
  expect(await screen.findByText('Saved Product.')).toBeInTheDocument();
});

test('closing with something typed asks first', () => {
  draw();
  fireEvent.click(screen.getByRole('button', { name: 'Add field' }));
  type('Name', 'Batch');
  fireEvent.keyDown(within(dialog()).getByLabelText('Name'), { key: 'Escape' });
  expect(within(dialog()).getByText('Discard what you typed?')).toBeInTheDocument();
  press('Keep editing');
  expect(within(dialog()).getByLabelText('Name')).toHaveValue('Batch');
  press('Cancel');
  press('Discard');
  expect(screen.queryByRole('dialog')).toBeNull();
});

test('someone else changed it meanwhile: it says so and offers Reload', async () => {
  draw({ onChange: async () => { throw new ConflictError('Changed.', { code: 'changed_elsewhere' }); } });
  fireEvent.click(screen.getByRole('button', { name: 'Edit Order number' }));
  type('Name', 'Order no.');
  press('Save');
  expect(await within(dialog()).findByText(/Someone else changed this field just now/)).toBeInTheDocument();
  expect(within(dialog()).getByRole('button', { name: 'Save' })).toBeDisabled();
  expect(within(dialog()).getByRole('button', { name: 'Reload' })).toBeInTheDocument();
});

test('Archive asks nothing and Undo brings it back', async () => {
  const calls = draw();
  menu('Product', 'Archive');
  expect(await screen.findByText('Archived Product. Its values are kept.')).toBeInTheDocument();
  expect(calls.change).toHaveBeenCalledWith(product.id, { updated_at: product.updated_at, archived: true });
  await waitFor(() => expect(document.activeElement).toHaveAttribute('role', 'status'));
  fireEvent.click(screen.getByRole('button', { name: 'Undo' }));
  await waitFor(() => expect(calls.change).toHaveBeenLastCalledWith(product.id, { updated_at: '2026-12-20T00:00:00Z', archived: false }));
  expect(await screen.findByText('Restored Product.')).toBeInTheDocument();
});

test('Delete is offered only for a field nothing used, and asks in place', async () => {
  const calls = draw();
  fireEvent.click(screen.getByRole('button', { name: 'Actions for Order number' }));
  expect(screen.queryByRole('menuitem', { name: 'Delete' })).toBeNull();
  fireEvent.click(screen.getByRole('menuitem', { name: 'Show its conversations' }));
  expect(calls.show).toHaveBeenCalledWith(order.id);
  menu('Product', 'Delete');
  const confirm = screen.getByRole('group', { name: 'Delete Product' });
  expect(confirm).toHaveTextContent('Delete this field for good? No conversation uses it.');
  expect(within(confirm).getByRole('button', { name: 'Cancel' })).toHaveFocus();
  fireEvent.click(within(confirm).getByRole('button', { name: 'Delete field' }));
  await waitFor(() => expect(calls.remove).toHaveBeenCalledWith(product.id));
  expect(await screen.findByText('Deleted Product.')).toBeInTheDocument();
});

test('a field moves one place, and an archived one is restored from its own list', async () => {
  const calls = draw();
  menu('Product', 'Move up');
  await waitFor(() => expect(calls.change).toHaveBeenCalledWith(product.id, { updated_at: product.updated_at, position: 0 }));
  fireEvent.click(screen.getByRole('button', { name: 'Archived (1)' }));
  fireEvent.click(screen.getByRole('button', { name: 'Restore Fax' }));
  expect(await screen.findByText('Restored Fax.')).toBeInTheDocument();
});

test('at 100 fields Add field says why it is off', () => {
  draw({ limit: 2 });
  expect(screen.getByRole('button', { name: 'Add field' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Add field' })).toHaveAccessibleDescription('2 of 2 fields. Archive one to add another.');
});

test('options the server keeps apart by case can still be edited; a new one like them is refused', async () => {
  const tier = field(1, 'Tier', { type: 'dropdown', options: [{ id: uuid(201), label: 'VIP', archived: false }, { id: uuid(202), label: 'vip', archived: false }] });
  const calls = draw({}, [tier]);
  fireEvent.click(screen.getByRole('button', { name: 'Edit Tier' }));
  type('Name', 'Plan tier');
  press('Save');
  await waitFor(() => expect(calls.change).toHaveBeenCalledWith(tier.id, { updated_at: tier.updated_at, name: 'Plan tier' }));
  fireEvent.click(screen.getByRole('button', { name: 'Edit Plan tier' }));
  press('Add option');
  type('Option 3', 'Vip');
  press('Save');
  expect(within(dialog()).getByText('“Vip” is in the list twice.')).toBeInTheDocument();
});

test('a saved option emptied of its name says to archive it, and nothing is sent', () => {
  const calls = draw();
  fireEvent.click(screen.getByRole('button', { name: 'Edit Product' }));
  type('Option 2', ' ');
  press('Save');
  expect(within(dialog()).getByText('Archive “Desk lamp” instead of clearing its name.')).toBeInTheDocument();
  expect(calls.change).not.toHaveBeenCalled();
});
