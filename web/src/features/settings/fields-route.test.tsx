import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { adminRoleRef, permissionsOf } from '../../test-roles';
import { FieldsRoute } from './fields-route';

const mocks = vi.hoisted(() => ({
  api: { me: vi.fn(), config: vi.fn() },
  fields: { listCounted: vi.fn(), create: vi.fn(), change: vi.fn(), remove: vi.fn() },
}));
// The settings frame asks for the router to guard against leaving unsaved text; there is none here.
vi.mock('@tanstack/react-router', () => ({ Link: () => null, useNavigate: () => vi.fn(), useRouter: () => undefined, useBlocker: () => undefined }));
vi.mock('../../api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('../../api/client')>()), api: mocks.api }));
vi.mock('../../api/conversation-fields', async (importOriginal) => ({ ...(await importOriginal<typeof import('../../api/conversation-fields')>()), fieldsApi: mocks.fields }));

test('adding the same field again after a lost answer goes under the same key, and another field under a new one', async () => {
  mocks.api.me.mockResolvedValue({ agent: { id: '11111111-1111-4111-8111-111111111111', email: 'ada@example.com', display_name: 'Ada', roles: [adminRoleRef], timezone_override: null, public_name: null },
    permissions: permissionsOf('admin'), workspace: { id: '22222222-2222-4222-8222-222222222222', slug: 'acme', name: 'Acme', timezone: 'UTC' }, timezone: 'UTC', token: null, plan: null });
  mocks.api.config.mockResolvedValue({ billing: { enabled: false } });
  mocks.fields.listCounted.mockResolvedValue({ items: [], limit: 100 });
  mocks.fields.create.mockRejectedValueOnce(new TypeError('offline')).mockResolvedValue({});
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><FieldsRoute /></QueryClientProvider>);
  const add = async (name: string, calls: number) => {
    if (!screen.queryByRole('dialog')) fireEvent.click((await screen.findAllByRole('button', { name: 'Add field' }))[0]!);
    fireEvent.change(within(screen.getByRole('dialog')).getByLabelText('Name'), { target: { value: name } });
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Add field' }));
    await vi.waitFor(() => expect(mocks.fields.create).toHaveBeenCalledTimes(calls));
  };
  await add('Order number', 1);
  await vi.waitFor(() => expect(within(screen.getByRole('dialog')).getByRole('button', { name: 'Add field' })).toBeEnabled());
  await add('Order number', 2);
  await vi.waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  await add('Order number', 3);
  const [lost, again, next] = mocks.fields.create.mock.calls.map((call) => call[1] as string);
  expect(again).toBe(lost);
  expect(next).not.toBe(again);
});
