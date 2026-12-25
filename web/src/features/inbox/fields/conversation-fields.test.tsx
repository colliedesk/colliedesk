import { QueryClient, QueryClientProvider, useMutation } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, expect, test, vi } from 'vitest';
import { ConflictError } from '../../../api/client';
import type { FieldValue } from '../../../api/conversation-fields';
import { PermissionsContext } from '../../../lib/permissions-context';
import { ConversationFields, OriginValues } from './conversation-fields';

const calls = vi.hoisted(() => ({ list: vi.fn(), values: vi.fn() }));
vi.mock('../../../api/conversation-fields', async (original) => ({ ...await original<typeof import('../../../api/conversation-fields')>(), fieldsApi: calls }));

let number = 0;
let conversationId = '';

const uuid = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
type Extra = Partial<{ name: string; type: 'text' | 'number' | 'dropdown' | 'date'; required_on_close: boolean; archived: boolean; value: string | null; option_id: string | null }>;
const field = (n: number, extra: Extra = {}): FieldValue => ({
  field: { id: uuid(n), name: extra.name ?? `Field ${n}`, type: extra.type ?? 'text', required_on_close: extra.required_on_close ?? false, archived: extra.archived ?? false },
  value: extra.value ?? null, option_id: extra.option_id ?? null, source: null, updated_at: null, updated_by_name: null,
});
const definition = (value: FieldValue, options: { id: string; label: string; archived?: boolean }[] = []) => ({
  ...value.field, position: 0, archived_at: null, options: options.map((option) => ({ archived: false, ...option })), conversations: null, imported_from: null, updated_at: '2026-12-01T00:00:00Z',
});
const serve = (items: FieldValue[], options: Record<string, { id: string; label: string; archived?: boolean }[]> = {}, missing: FieldValue[] = []) => {
  calls.values.mockResolvedValue({ items, missing_to_close: missing.map((item) => ({ id: item.field.id, name: item.field.name, type: item.field.type })) });
  calls.list.mockResolvedValue({ items: items.map((item) => definition(item, options[item.field.id])), limit: 100 });
};

const update = vi.fn();
const closed = vi.fn();
const newClient = () => new QueryClient({ defaultOptions: { queries: { retry: false } } });

// A status change that runs as the inbox runs it, so a refusal reaches the mutation cache.
function Resolver({ change }: { change: { status: 'resolved' | 'closed'; notify?: boolean } }) {
  const mutation = useMutation({ mutationFn: (value: { conversationId: string; changes: unknown }) => update(value.conversationId, value.changes) });
  return <button type="button" onClick={() => mutation.mutate({ conversationId, changes: change })}>Outside resolve</button>;
}

const draw = ({ permissions, client = newClient(), status = 'open' as const, resolve }: { permissions?: string[]; client?: QueryClient; status?: 'open' | 'resolved'; resolve?: { status: 'resolved' | 'closed'; notify?: boolean } } = {}) => render(
  <QueryClientProvider client={client}>
    <PermissionsContext.Provider value={permissions}>
      <aside onKeyDown={(event) => { if (event.key === 'Escape') closed(); }}>
        <ConversationFields conversation={{ id: conversationId, status: status! }} onUpdate={update} />
      </aside>
      {resolve && <Resolver change={resolve} />}
    </PermissionsContext.Provider>
  </QueryClientProvider>);

beforeEach(() => {
  conversationId = `10000000-0000-4000-8000-${String(++number).padStart(12, '0')}`;
  for (const call of [calls.list, calls.values, update, closed]) call.mockReset();
  update.mockResolvedValue(undefined);
});

test('a workspace with no field draws nothing', async () => {
  serve([]);
  draw();
  await waitFor(() => expect(calls.values).toHaveBeenCalledWith(conversationId));
  expect(screen.queryByRole('heading', { name: 'Fields' })).toBeNull();
});

test('each field in its place with its value, or Needed or None when empty', async () => {
  serve([field(1, { name: 'Order number', required_on_close: true }), field(2, { name: 'Refund', type: 'number', value: '1249.50' }), field(3, { name: 'Note' })]);
  draw();
  expect(await screen.findByRole('textbox', { name: 'Order number' })).toHaveAttribute('placeholder', 'Needed');
  expect(screen.getByRole('textbox', { name: 'Order number' })).toHaveAttribute('aria-required', 'true');
  expect(screen.getByRole('textbox', { name: 'Refund' })).toHaveValue('1249.50');
  expect(screen.getByRole('textbox', { name: 'Note' })).toHaveAttribute('placeholder', 'None');
});

test('a text is saved on leaving the field and on Enter, not while a character is being composed', async () => {
  serve([field(1, { name: 'Order number' })]);
  draw();
  const input = await screen.findByRole('textbox', { name: 'Order number' });
  fireEvent.change(input, { target: { value: 'A-1' } });
  fireEvent.keyDown(input, { key: 'Enter', isComposing: true });
  expect(update).not.toHaveBeenCalled();
  fireEvent.keyDown(input, { key: 'Enter' });
  await waitFor(() => expect(update).toHaveBeenCalledWith(conversationId, { fields: [{ id: uuid(1), value: 'A-1' }] }));
  update.mockClear();
  fireEvent.change(input, { target: { value: 'A-2' } });
  fireEvent.blur(input);
  await waitFor(() => expect(update).toHaveBeenCalledWith(conversationId, { fields: [{ id: uuid(1), value: 'A-2' }] }));
});

test('a number with a comma is not sent and says how to write it', async () => {
  serve([field(1, { name: 'Refund', type: 'number' })]);
  draw();
  const input = await screen.findByRole('textbox', { name: 'Refund' });
  fireEvent.change(input, { target: { value: '1,249.50' } });
  fireEvent.blur(input);
  expect(screen.getByRole('alert')).toHaveTextContent('Use digits and a dot, like 1249.50.');
  expect(input).toHaveAttribute('aria-invalid', 'true');
  expect(update).not.toHaveBeenCalled();
});

test('Escape drops typed text and keeps the drawer open; with nothing typed it reaches it', async () => {
  serve([field(1, { name: 'Order number', value: 'A-1' })]);
  draw();
  const input = await screen.findByRole('textbox', { name: 'Order number' });
  fireEvent.change(input, { target: { value: 'typo' } });
  fireEvent.keyDown(input, { key: 'Escape' });
  expect(input).toHaveValue('A-1');
  expect(closed).not.toHaveBeenCalled();
  fireEvent.keyDown(input, { key: 'Escape' });
  expect(closed).toHaveBeenCalled();
});

test('a dropdown saves the option, None clears, and a refused pick goes back with why', async () => {
  const product = field(1, { name: 'Product', type: 'dropdown', value: 'Desk', option_id: uuid(11) });
  serve([product], { [uuid(1)]: [{ id: uuid(11), label: 'Desk' }, { id: uuid(12), label: 'Lamp' }, { id: uuid(13), label: 'Old', archived: true }] });
  update.mockRejectedValueOnce(new Error('API 500'));
  draw();
  const select = await screen.findByRole('combobox', { name: 'Product' });
  expect(within(select).queryByRole('option', { name: /Old/ })).toBeNull();
  fireEvent.change(select, { target: { value: uuid(12) } });
  expect(update).toHaveBeenCalledWith(conversationId, { fields: [{ id: uuid(1), value: uuid(12) }] });
  expect(await screen.findByRole('alert')).toHaveTextContent('Not saved. Pick it again.');
  expect(select).toHaveValue(uuid(11));
  fireEvent.change(select, { target: { value: '' } });
  expect(update).toHaveBeenLastCalledWith(conversationId, { fields: [{ id: uuid(1), value: null }] });
});

test('a failed text save keeps the text and offers to try again, also after another conversation', async () => {
  serve([field(1, { name: 'Order number' })]);
  update.mockRejectedValueOnce(new Error('API 500'));
  const view = draw();
  const input = await screen.findByRole('textbox', { name: 'Order number' });
  fireEvent.change(input, { target: { value: 'A-9' } });
  fireEvent.blur(input);
  expect(await screen.findByRole('alert')).toHaveTextContent('Not saved. Your text is still here.');
  view.unmount();
  draw();
  expect(await screen.findByRole('textbox', { name: 'Order number' })).toHaveValue('A-9');
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  await waitFor(() => expect(update).toHaveBeenCalledTimes(2));
});

test('more than 8 fields: empty ones that are not needed wait behind Show, and a cleared one stays', async () => {
  serve([field(1, { name: 'Order number', value: 'A-1' }), field(2, { name: 'Product', required_on_close: true }), ...Array.from({ length: 7 }, (_, n) => field(n + 3, { name: `Extra ${n}` }))]);
  draw();
  const order = await screen.findByRole('textbox', { name: 'Order number' });
  expect(screen.queryByRole('textbox', { name: 'Extra 0' })).toBeNull();
  expect(screen.getByRole('textbox', { name: 'Product' })).toBeInTheDocument();
  fireEvent.change(order, { target: { value: '' } });
  fireEvent.blur(order);
  expect(screen.getByRole('textbox', { name: 'Order number' })).toBeInTheDocument();
  const show = screen.getByRole('button', { name: 'Show 7 empty fields' });
  expect(show).toHaveAttribute('aria-expanded', 'false');
  fireEvent.click(show);
  expect(screen.getByRole('textbox', { name: 'Extra 0' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Hide empty fields' })).toHaveAttribute('aria-expanded', 'true');
});

test('an archived value reads only, and clearing it asks first', async () => {
  serve([field(1, { name: 'Old region', value: 'EMEA', archived: true })]);
  draw();
  expect(await screen.findByText('Old region (archived)')).toBeInTheDocument();
  expect(screen.queryByRole('textbox')).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: 'Clear Old region' }));
  expect(screen.getByText('Delete this value for good? This field is archived, so nobody can fill it in again.')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Keep' })).toHaveFocus();
  fireEvent.click(screen.getByRole('button', { name: 'Delete value' }));
  await waitFor(() => expect(update).toHaveBeenCalledWith(conversationId, { fields: [{ id: uuid(1), value: null }] }));
});

test('without conversations:update only values show, dates written out, and nothing when there is none', async () => {
  serve([field(1, { name: 'Delivered on', type: 'date', value: '2026-12-18' }), field(2, { name: 'Product' })]);
  draw({ permissions: ['conversations:read'] });
  expect(await screen.findByText('Dec 18, 2026')).toBeInTheDocument();
  expect(screen.queryByText('Product')).toBeNull();
  expect(screen.queryByRole('textbox')).toBeNull();
});

test('a refused resolve names the empty fields and runs again from the card once they are filled', async () => {
  const order = field(1, { name: 'Order number', required_on_close: true });
  const product = field(2, { name: 'Product', required_on_close: true });
  serve([order, product], {}, [order, product]);
  update.mockRejectedValueOnce(new ConflictError('Fill in Order number and Product before you resolve this conversation.', {
    code: 'required_fields_missing', missing: [{ conversation_id: conversationId, ref: '#1', fields: [order, product].map((item) => ({ id: item.field.id, name: item.field.name, type: item.field.type })) }],
  }));
  draw({ resolve: { status: 'resolved' } });
  await screen.findByRole('textbox', { name: 'Order number' });
  fireEvent.click(screen.getByRole('button', { name: 'Outside resolve' }));
  const card = await screen.findByText(/Fill in/, { selector: '.cf-stop p' });
  expect(card).toHaveTextContent('Fill in Order number and Product, then resolve.');
  const press = within(card.parentElement!).getByRole('button', { name: 'Resolve' });
  expect(press).toHaveAttribute('aria-disabled', 'true');
  expect(screen.getByRole('textbox', { name: 'Order number' })).toHaveAttribute('aria-invalid', 'true');
  expect(screen.getAllByText('Fill this in to resolve.')).toHaveLength(2);
  await waitFor(() => expect(screen.getByRole('textbox', { name: 'Order number' })).toHaveFocus());
  fireEvent.change(screen.getByRole('textbox', { name: 'Order number' }), { target: { value: 'A-1' } });
  fireEvent.blur(screen.getByRole('textbox', { name: 'Order number' }));
  fireEvent.change(screen.getByRole('textbox', { name: 'Product' }), { target: { value: 'L' } });
  expect(press).not.toHaveAttribute('aria-disabled', 'true');
  expect(screen.getByText('Everything needed is filled in.')).toBeInTheDocument();
  update.mockClear();
  await act(async () => { fireEvent.click(press); });
  await waitFor(() => expect(update).toHaveBeenCalledWith(conversationId, { status: 'resolved' }));
  await waitFor(() => expect(document.querySelector('.cf-stop')).toBeNull());
});

test('a close that was refused says close, and keeps the choice not to tell', async () => {
  const order = field(1, { name: 'Order number', required_on_close: true });
  serve([order], {}, [order]);
  update.mockRejectedValueOnce(new ConflictError('no', { code: 'required_fields_missing', missing: [{ conversation_id: conversationId, ref: '#1', fields: [{ id: order.field.id, name: 'Order number', type: 'text' }] }] }));
  draw({ resolve: { status: 'closed', notify: false } });
  await screen.findByRole('textbox', { name: 'Order number' });
  fireEvent.click(screen.getByRole('button', { name: 'Outside resolve' }));
  expect(await screen.findByText(/then close\./, { selector: '.cf-stop p' })).toBeInTheDocument();
  expect(screen.getByText('Fill this in to close.')).toBeInTheDocument();
  fireEvent.change(screen.getByRole('textbox', { name: 'Order number' }), { target: { value: 'A-1' } });
  fireEvent.click(screen.getByRole('button', { name: 'Close' }));
  await waitFor(() => expect(update).toHaveBeenLastCalledWith(conversationId, { status: 'closed', notify: false }));
});

test('values that fit no field show under the imported ticket, the rest behind Show more', () => {
  render(<OriginValues id="c" values={Array.from({ length: 5 }, (_, n) => ({ name: `cf_${n}`, label: `Old ${n}`, value: n === 0 ? [{ id: 1 }] : 'x' }))} />);
  expect(screen.getByText('Old 0')).toBeInTheDocument();
  expect(screen.getByText('[{"id":1}]')).toBeInTheDocument();
  expect(screen.queryByText('Old 4')).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: 'Show 2 more' }));
  expect(screen.getByText('Old 4')).toBeInTheDocument();
});

// The group at the source (#442) is written only while it is not the group the conversation is in.
test('the imported ticket says its group in Freshdesk only where it differs from the current one', async () => {
  const client = new QueryClient();
  const seed = (id: string, group: string, was: { id: string; name: string }) => client.setQueryData(['conversations', 'one', id], { group: { id: uuid(1), name: group, archived: false }, origin: { group: was } });
  seed('moved', 'Technical', { id: '4300121', name: 'Billing' });
  seed('same', 'Billing', { id: '4300121', name: 'Billing' });
  seed('gone', 'Billing', { id: '4300122', name: '' });
  const view = render(<QueryClientProvider client={client}><OriginValues id="moved" /></QueryClientProvider>);
  expect(screen.getByText('Group in Freshdesk').parentElement).toHaveTextContent('Group in FreshdeskBilling');
  view.rerender(<QueryClientProvider client={client}><OriginValues id="same" /></QueryClientProvider>);
  expect(screen.queryByText('Group in Freshdesk')).not.toBeInTheDocument();
  view.rerender(<QueryClientProvider client={client}><OriginValues id="gone" /></QueryClientProvider>);
  expect(screen.getByText('Group in Freshdesk').parentElement).toHaveTextContent('4300122');
});
