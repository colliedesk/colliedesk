import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { ConflictError, InvalidRequestError } from '../../../api/client';
import type { Webhook, WebhookDelivery } from '../../../api/webhooks';
import { permissionsOf, rolesOf } from '../../../test-roles';
import { WebhooksRoute } from './webhooks-route';

const mocks = vi.hoisted(() => ({
  api: { me: vi.fn(), config: vi.fn(), channelCounts: vi.fn(), billing: vi.fn() },
  hooks: { list: vi.fn(), create: vi.fn(), change: vi.fn(), remove: vi.fn(), rotate: vi.fn(), test: vi.fn(), deliveries: vi.fn(), resend: vi.fn() },
}));
// The settings frame asks for the router to guard against leaving unsaved text; there is none here.
vi.mock('@tanstack/react-router', () => ({ Link: () => null, useNavigate: () => vi.fn(), useRouter: () => undefined, useBlocker: () => undefined }));
vi.mock('../../../api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('../../../api/client')>()), api: mocks.api }));
vi.mock('../../../api/webhooks', async (importOriginal) => ({ ...(await importOriginal<typeof import('../../../api/webhooks')>()), webhooksApi: mocks.hooks }));

const id = (n: number) => `00000000-0000-4000-8000-00000000000${n}`;
const hook = (n: number, extra: Partial<Webhook> = {}): Webhook => ({
  id: id(n), name: `Hook ${n}`, url: `https://hooks.example.com/${n}`, events: ['conversation.created', 'conversation.assigned', 'conversation.status_changed', 'conversation.customer_replied'],
  include_message: false, enabled: true, off_reason: null, off_at: null, last_success_at: null, failing_since: null, waiting: 0, updated_at: '2026-12-20T10:00:00Z', ...extra,
});
const delivery = (n: number, extra: Partial<WebhookDelivery> = {}): WebhookDelivery => ({
  id: id(n), event_id: id(n), type: 'conversation.status_changed', conversation: { id: id(8), ref: '#1042' }, status: 'sent', reason: null, attempts: 1,
  log: [{ at: '2026-12-25T10:41:00Z', code: 200, error: null, ms: 142 }], next_attempt_at: null, body: '{"id":"evt","type":"conversation.status_changed"}', created_at: '2026-12-25T10:41:00Z', ...extra,
});

// Built at run time: a whole secret in the source looks like a leaked one (tests/webhook-secret-literal-test.sh).
const SECRET = `whsec_${btoa('not a secret, only for the tests')}`;
const me = (role: 'admin' | 'agent', workspace: object = {}) => ({
  agent: { id: id(1), email: 'sam@example.com', display_name: 'Sam', roles: rolesOf(role), timezone_override: null, public_name: null },
  permissions: permissionsOf(role), workspace: { id: id(2), slug: 'acme', name: 'Acme', timezone: 'UTC', ...workspace }, timezone: 'UTC', token: null, plan: null,
});

let held: Webhook[] = [];
let log: WebhookDelivery[] = [];
afterEach(() => { vi.useRealTimers(); });
beforeEach(() => {
  // The dates of the fixtures are read on the day after them, whatever day the test runs.
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(new Date('2026-12-26T00:00:00Z'));
  held = [];
  log = [];
  for (const group of [mocks.api, mocks.hooks]) for (const each of Object.values(group)) each.mockReset();
  mocks.api.me.mockResolvedValue(me('admin'));
  mocks.api.config.mockResolvedValue({ billing: { enabled: false } });
  mocks.api.channelCounts.mockResolvedValue({ items: [] });
  mocks.hooks.list.mockImplementation(async () => ({ items: held, limit: 10, can_store_secrets: true }));
  mocks.hooks.deliveries.mockImplementation(async (_hook: string, query: { status?: string[]; page?: number }) => ({
    items: log.filter((each) => !query.status || query.status.includes(each.status)), page: query.page ?? 1, has_more: false,
  }));
});

function Page({ start }: { start?: string }) {
  const [open, setOpen] = useState(start);
  return <><button type="button" onClick={() => setOpen(undefined)}>to the list</button><WebhooksRoute webhookId={open} onOpen={(next) => setOpen(next)} /></>;
}
function show(start?: string) {
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}><Page start={start} /></QueryClientProvider>);
}
const dialog = () => screen.getByRole('dialog');
const type = (label: string, value: string) => fireEvent.change(within(dialog()).getByLabelText(label), { target: { value } });
const press = (name: string, scope: HTMLElement = document.body) => fireEvent.click(within(scope).getByRole('button', { name }));
const menu = (who: string, item: string) => {
  press(`Actions for ${who}`);
  fireEvent.click(screen.getByRole('menuitem', { name: item }));
};

test('only an admin sees webhooks, and nothing is asked for otherwise', async () => {
  mocks.api.me.mockResolvedValue(me('agent'));
  show();
  expect(await screen.findByText('Only admins see webhooks: an address often holds a key.')).toBeInTheDocument();
  expect(mocks.hooks.list).not.toHaveBeenCalled();
});

// A webhook is told about customers, so choosing what it gets and reading its log also take the right to read them.
const without = (permission: string) => ({ ...me('admin'), permissions: permissionsOf('admin').filter((each) => each !== permission) });
const lockedLine = 'To add, edit, turn on or off, or see deliveries, your role must also read conversations and messages.';

test('without reading messages the list is there, and adding, editing and turning on or off are locked with one reason', async () => {
  mocks.api.me.mockResolvedValue(without('messages:read'));
  held = [hook(1), hook(2, { enabled: false, off_reason: 'person' })];
  show();
  await screen.findByRole('button', { name: 'Open Hook 1' });
  expect(screen.getAllByText(lockedLine)).toHaveLength(1);
  expect(screen.getByRole('button', { name: 'Add webhook' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Add webhook' })).toHaveAccessibleDescription(lockedLine);
  expect(screen.getByRole('button', { name: 'Turn on Hook 2' })).toBeDisabled();
  press('Actions for Hook 1');
  expect(screen.getAllByRole('menuitem').map((item) => item.textContent)).toEqual(['Send test', 'Delete']);
});

test('without reading conversations the page of a webhook asks for no log and keeps Send test, New secret and Delete', async () => {
  mocks.api.me.mockResolvedValue(without('conversations:read'));
  held = [hook(1)];
  show(id(1));
  await screen.findByRole('heading', { name: 'Hook 1' });
  expect(screen.getAllByText(lockedLine)).toHaveLength(1);
  expect(screen.getByRole('button', { name: 'Edit' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Send test' })).toBeEnabled();
  expect(screen.queryByRole('heading', { name: 'Deliveries' })).toBeNull();
  press('Actions for Hook 1');
  expect(screen.getAllByRole('menuitem').map((item) => item.textContent)).toEqual(['New secret', 'Delete']);
  expect(mocks.hooks.deliveries).not.toHaveBeenCalled();
});

test('a sandbox is told that it sends nothing, with no button', async () => {
  mocks.api.me.mockResolvedValue(me('admin', { sandbox: true }));
  show();
  expect(await screen.findByText('A sandbox sends nothing out. Add webhooks in your real workspace.')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Add webhook' })).toBeNull();
});

test('the empty page says what a webhook does and where to read how', async () => {
  show();
  expect(await screen.findByRole('heading', { name: 'Keep your other tools up to date' })).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'How it works' })).toHaveAttribute('href', 'https://colliedesk.com/docs/webhooks');
  expect(screen.getByRole('button', { name: 'Add webhook' })).toBeEnabled();
});

test('a server with no key says who must add one and offers no add', async () => {
  mocks.hooks.list.mockResolvedValue({ items: [], limit: 10, can_store_secrets: false });
  show();
  expect(await screen.findByText(/This server cannot store secrets yet/)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Add webhook' })).toBeDisabled();
  expect(screen.getByRole('link', { name: 'How to add one' })).toHaveAttribute('href', expect.stringContaining('environment-variables.md#variables'));
});

test('ten webhooks of ten is a full list and Add says why it is off', async () => {
  held = Array.from({ length: 10 }, (_, at) => hook(at));
  show();
  expect(await screen.findByText('10 of 10 webhooks. Delete one to add another.')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Add webhook' })).toBeDisabled();
});

test('each row says its state: off, turned off, failing, working or nothing yet', async () => {
  held = [
    hook(1, { enabled: false, off_reason: 'person' }),
    hook(2, { enabled: false, off_reason: 'failing' }),
    hook(3, { enabled: false, off_reason: 'gone' }),
    hook(4, { failing_since: '2026-12-24T15:10:00Z', waiting: 14 }),
    hook(5, { failing_since: '2026-12-24T15:10:00Z' }),
    hook(6, { last_success_at: '2026-12-25T10:41:00Z' }),
    hook(7),
    hook(8, { enabled: false, off_reason: 'restored' }),
  ];
  show();
  await screen.findByRole('button', { name: 'Open Hook 1' });
  const rows = within(screen.getByRole('region', { name: 'Webhooks' })).getAllByRole('listitem');
  expect(rows.map((row) => row.querySelector('.wh-state')?.textContent)).toEqual([
    'Off', 'Turned off: failed for 3 days', 'Turned off: the address says it is gone', 'Failing since Dec 24, 3:10 PM. 14 waiting',
    'Failing since Dec 24, 3:10 PM', 'Working, last sent Dec 25, 10:41 AM', 'Nothing sent yet', 'Turned off: restored from a backup',
  ]);
  // A webhook that is off has one way in from its row; the others have their menu.
  expect(within(rows[0]!).getByRole('button', { name: 'Turn on Hook 1' })).toBeInTheDocument();
  expect(within(rows[0]!).queryByRole('button', { name: 'Actions for Hook 1' })).toBeNull();
  expect(within(rows[6]!).getByRole('button', { name: 'Actions for Hook 7' })).toBeInTheDocument();
});

test('adding a webhook refuses an empty or half address and no events, in the words of the field', async () => {
  show();
  fireEvent.click(await screen.findByRole('button', { name: 'Add webhook' }));
  press('Add webhook', dialog());
  expect(await within(dialog()).findByText('Enter the address to send to.')).toBeInTheDocument();
  type('Address (URL)', 'hooks.acme.example');
  press('Add webhook', dialog());
  expect(within(dialog()).getByText('Enter a full address, such as https://hooks.example.com/colliedesk.')).toBeInTheDocument();
  expect(within(dialog()).getByLabelText('Address (URL)')).toHaveFocus();
  type('Address (URL)', 'https://hooks.acme.example/in');
  for (const name of ['A conversation is created', 'It is assigned or unassigned', 'Its status changes', 'The customer replies'])
    fireEvent.click(within(dialog()).getByRole('checkbox', { name }));
  press('Add webhook', dialog());
  expect(within(dialog()).getByText('Pick at least one.')).toBeInTheDocument();
  expect(mocks.hooks.create).not.toHaveBeenCalled();
});

test('the customer\'s text is off at first, needs replies, and the name is the address\'s host', async () => {
  show();
  fireEvent.click(await screen.findByRole('button', { name: 'Add webhook' }));
  const include = within(dialog()).getByRole('checkbox', { name: 'Include what the customer wrote' });
  expect(include).not.toBeChecked();
  expect(within(dialog()).getByText(/^Always sent: the customer’s name and email, and the subject\./)).toBeInTheDocument();
  fireEvent.click(include);
  expect(within(dialog()).getByText(/^The text of each customer reply is sent too\. Always sent:/)).toBeInTheDocument();
  fireEvent.click(within(dialog()).getByRole('checkbox', { name: 'The customer replies' }));
  expect(include).toBeDisabled();
  expect(within(dialog()).getByText(/^Needs “The customer replies”\./)).toBeInTheDocument();
  expect(within(dialog()).getByLabelText('Name (optional)')).toHaveAttribute('placeholder', 'Named after its address');
  type('Address (URL)', 'https://hooks.acme.example/in');
  expect(within(dialog()).getByLabelText('Name (optional)')).toHaveAttribute('placeholder', 'hooks.acme.example');
});

test('a private address is refused with the server\'s own words under the address', async () => {
  mocks.hooks.create.mockRejectedValue(new InvalidRequestError('This is a private address, which this server does not reach. Use a public https address.',
    { code: 'blocked_address', fields: { url: 'private' } }));
  show();
  fireEvent.click(await screen.findByRole('button', { name: 'Add webhook' }));
  type('Address (URL)', 'http://192.168.1.20/in');
  press('Add webhook', dialog());
  expect(await within(dialog()).findByText('This is a private address, which this server does not reach. Use a public https address.')).toBeInTheDocument();
  expect(within(dialog()).getByLabelText('Address (URL)')).toHaveAttribute('aria-invalid', 'true');
  expect(within(dialog()).getByLabelText('Address (URL)')).toHaveFocus();
});

test('after adding, the same box shows the secret once and tests it, and the new row takes the focus when it closes', async () => {
  mocks.hooks.create.mockImplementation(async () => { held = [hook(1, { name: 'hooks.acme.example' })]; return { webhook: held[0]!, secret: SECRET }; });
  mocks.hooks.test.mockResolvedValue({ delivery: delivery(2, { type: 'webhook.test', conversation: null }) });
  show();
  fireEvent.click(await screen.findByRole('button', { name: 'Add webhook' }));
  const box = dialog();
  type('Address (URL)', 'https://hooks.acme.example/in');
  press('Add webhook', dialog());
  expect(await screen.findByRole('dialog', { name: 'hooks.acme.example is on' })).toBe(box);
  expect(mocks.hooks.create).toHaveBeenCalledWith({ name: 'hooks.acme.example', url: 'https://hooks.acme.example/in',
    events: ['conversation.created', 'conversation.assigned', 'conversation.status_changed', 'conversation.customer_replied'], include_message: false }, expect.any(String));
  const secret = within(box).getByRole('textbox', { name: 'Signing secret' });
  expect(secret).toHaveValue(SECRET);
  expect(secret).toHaveFocus();
  expect(within(box).getByRole('button', { name: 'Copy the signing secret' })).toBeInTheDocument();
  expect(within(box).getByRole('link', { name: 'How to check it' })).toHaveAttribute('href', 'https://colliedesk.com/docs/webhooks');
  expect(within(box).getByRole('status')).toHaveTextContent('Next: send a test to see that it arrives.');
  press('Send test', box);
  expect(await within(box).findByText('It arrived. The address answered 200 in 142 ms.')).toBeInTheDocument();
  expect(within(box).getByRole('button', { name: 'Send again' })).toBeInTheDocument();
  press('Done', box);
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  await waitFor(() => expect(screen.getByRole('button', { name: 'Open hooks.acme.example' })).toHaveFocus());
});

test('a test that fails says why, and editing the address keeps the secret', async () => {
  mocks.hooks.create.mockImplementation(async () => { held = [hook(1)]; return { webhook: held[0]!, secret: SECRET }; });
  mocks.hooks.test.mockResolvedValue({ delivery: delivery(2, { type: 'webhook.test', status: 'failed', reason: 'exhausted', log: [{ at: '2026-12-25T10:41:00Z', code: 404, error: null, ms: 90 }] }) });
  mocks.hooks.change.mockImplementation(async () => hook(1, { url: 'https://hooks.example.com/right' }));
  show();
  fireEvent.click(await screen.findByRole('button', { name: 'Add webhook' }));
  type('Address (URL)', 'https://hooks.example.com/1');
  press('Add webhook', dialog());
  await screen.findByRole('dialog', { name: 'Hook 1 is on' });
  press('Send test', dialog());
  expect(await within(dialog()).findByText('Answered 404 in 90 ms. Check the address, then send again.')).toBeInTheDocument();
  press('Edit address', dialog());
  // Esc goes back to the secret, never closes the box.
  fireEvent.keyDown(within(dialog()).getByLabelText('Address (URL)'), { key: 'Escape' });
  expect(within(dialog()).getByRole('textbox', { name: 'Signing secret' })).toHaveValue(SECRET);
  expect(within(dialog()).getByRole('button', { name: 'Edit address' })).toHaveFocus();
  press('Edit address', dialog());
  type('Address (URL)', 'https://hooks.example.com/right');
  press('Save', dialog());
  await waitFor(() => expect(within(dialog()).getByRole('textbox', { name: 'Signing secret' })).toHaveValue(SECRET));
  expect(within(dialog()).getByRole('button', { name: 'Send test' })).toHaveFocus();
});

test('a repeat that comes back without the secret says it cannot be shown again', async () => {
  mocks.hooks.create.mockImplementation(async () => { held = [hook(1)]; return { webhook: held[0]! }; });
  show();
  fireEvent.click(await screen.findByRole('button', { name: 'Add webhook' }));
  type('Address (URL)', 'https://hooks.example.com/1');
  press('Add webhook', dialog());
  expect(await screen.findByText('The secret was shown once and cannot be shown again. Make a new one from the webhook’s menu.')).toBeInTheDocument();
  expect(screen.queryByRole('textbox', { name: 'Signing secret' })).toBeNull();
});

test('closing a typed form asks before dropping it', async () => {
  show();
  fireEvent.click(await screen.findByRole('button', { name: 'Add webhook' }));
  type('Address (URL)', 'https://a.example');
  press('Cancel', dialog());
  expect(within(dialog()).getByText('Discard what you typed?')).toBeInTheDocument();
  press('Keep editing', dialog());
  press('Cancel', dialog());
  press('Discard', dialog());
  expect(screen.queryByRole('dialog')).toBeNull();
});

test('a change made elsewhere is said, with Reload', async () => {
  held = [hook(1)];
  mocks.hooks.change.mockRejectedValue(new ConflictError('changed', { code: 'changed_elsewhere' }));
  show();
  await screen.findByRole('button', { name: 'Open Hook 1' });
  menu('Hook 1', 'Edit');
  type('Name (optional)', 'Other');
  press('Save', dialog());
  expect(await within(dialog()).findByText('Someone else changed this webhook just now. Reload to see it; what you typed here is lost.')).toBeInTheDocument();
  expect(within(dialog()).getByRole('button', { name: 'Reload' })).toBeInTheDocument();
});

test('a save sends only what changed, with the time it was read at', async () => {
  held = [hook(1)];
  mocks.hooks.change.mockResolvedValue(hook(1, { name: 'Warehouse' }));
  show();
  await screen.findByRole('button', { name: 'Open Hook 1' });
  menu('Hook 1', 'Edit');
  type('Name (optional)', 'Warehouse');
  press('Save', dialog());
  await waitFor(() => expect(mocks.hooks.change).toHaveBeenCalledWith(id(1), { updated_at: '2026-12-20T10:00:00Z', name: 'Warehouse' }));
});

test('Send test from a row sends once, then shows the page with the answer', async () => {
  held = [hook(1)];
  mocks.hooks.test.mockResolvedValue({ delivery: delivery(2, { type: 'webhook.test' }) });
  show();
  await screen.findByRole('button', { name: 'Open Hook 1' });
  menu('Hook 1', 'Send test');
  expect(await screen.findByRole('heading', { name: 'Hook 1' })).toBeInTheDocument();
  expect(await screen.findByText('It arrived. The address answered 200 in 142 ms.')).toBeInTheDocument();
  expect(mocks.hooks.test).toHaveBeenCalledTimes(1);
  // Coming back to the page does not send again.
  press('to the list');
  fireEvent.click(await screen.findByRole('button', { name: 'Open Hook 1' }));
  await screen.findByRole('heading', { name: 'Hook 1' });
  expect(mocks.hooks.test).toHaveBeenCalledTimes(1);
});

test('the test limit is said in its own words', async () => {
  held = [hook(1)];
  mocks.hooks.test.mockRejectedValue(new ConflictError('too many', { code: 'rate_limited' }));
  show(id(1));
  press('Send test', (await screen.findByRole('heading', { name: 'Hook 1' })).closest('.wh-top') as HTMLElement);
  expect(await screen.findByText('10 tests a minute is the most. Try again in a moment.')).toBeInTheDocument();
});

test('a webhook that is gone says so over the list', async () => {
  held = [hook(1)];
  show(id(9));
  expect(await screen.findByText('This webhook is no longer here.')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Open Hook 1' })).toBeInTheDocument();
});

test('the page of a webhook shows its address, events and text setting, and its title takes the focus', async () => {
  held = [hook(1, { events: ['conversation.created', 'conversation.status_changed'] })];
  show(id(1));
  expect(await screen.findByRole('heading', { name: 'Hook 1' })).toHaveFocus();
  expect(screen.getByRole('link', { name: 'All webhooks' })).toHaveAttribute('href', '/settings/webhooks');
  expect(screen.getByText('https://hooks.example.com/1')).toBeInTheDocument();
  expect(screen.getByText('Created, status changes')).toBeInTheDocument();
  expect(screen.getByText('Not included')).toBeInTheDocument();
  expect(screen.getByText('Deliveries are kept for 30 days.')).toBeInTheDocument();
});

test('message text is said to be included only when customer replies are sent', async () => {
  held = [hook(1, { events: ['conversation.created'], include_message: true }), hook(2, { events: ['conversation.customer_replied'], include_message: true })];
  show(id(1));
  expect(await screen.findByText('Not included')).toBeInTheDocument();
  expect(screen.queryByText('Included in each customer reply')).toBeNull();
  press('to the list');
  fireEvent.click(await screen.findByRole('button', { name: 'Open Hook 2' }));
  expect(await screen.findByText('Included in each customer reply')).toBeInTheDocument();
});

test('turning off with deliveries waiting asks first, and Cancel has the focus', async () => {
  held = [hook(1, { waiting: 14 })];
  mocks.hooks.change.mockImplementation(async () => { held = [hook(1, { enabled: false, off_reason: 'person' })]; return held[0]; });
  show(id(1));
  await screen.findByRole('heading', { name: 'Hook 1' });
  menu('Hook 1', 'Turn off');
  expect(screen.getByText('Turn off Hook 1? 14 waiting deliveries will not be sent, nor will changes made while it is off.')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Cancel' })).toHaveFocus();
  expect(mocks.hooks.change).not.toHaveBeenCalled();
  press('Turn off');
  expect(await screen.findByText('Off. Changes made while it is off are not sent.')).toBeInTheDocument();
  expect(mocks.hooks.change).toHaveBeenCalledWith(id(1), { updated_at: '2026-12-20T10:00:00Z', enabled: false });
});

test('turning off with nothing waiting is at once, and Turn on brings it back with a way to resend', async () => {
  held = [hook(1)];
  log = [delivery(3, { status: 'failed', reason: 'exhausted', attempts: 8 })];
  mocks.hooks.change.mockImplementation(async (_id: string, value: { enabled: boolean }) => {
    held = [value.enabled ? hook(1) : hook(1, { enabled: false, off_reason: 'person' })];
    return held[0];
  });
  mocks.hooks.resend.mockResolvedValue({ queued: 12 });
  show(id(1));
  await screen.findByRole('heading', { name: 'Hook 1' });
  menu('Hook 1', 'Turn off');
  expect(await screen.findByText('Off. Changes made while it is off are not sent.')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Send test' })).toBeNull();
  expect(screen.queryByRole('button', { name: 'Send all failed again' })).toBeNull();
  press('Turn on', screen.getByRole('heading', { name: 'Hook 1' }).closest('.wh-top') as HTMLElement);
  expect(await screen.findByText('On. Changes from now on are sent.')).toBeInTheDocument();
  // One button of that name while the note offers it.
  await waitFor(() => expect(screen.getAllByRole('button', { name: 'Send all failed again' })).toHaveLength(1));
  press('Send all failed again');
  expect(await screen.findByText('12 deliveries will be sent again.')).toBeInTheDocument();
  expect(mocks.hooks.resend).toHaveBeenCalledWith(id(1), { all_failed: true }, expect.any(String));
});

test('a webhook turned off by failures or by 410 says which, and since when', async () => {
  held = [hook(1, { enabled: false, off_reason: 'failing', off_at: '2026-12-25T15:10:00Z' })];
  show(id(1));
  expect(await screen.findByText('Nothing got through for 3 days, so it was turned off.')).toBeInTheDocument();
  expect(screen.getByText(/Fix the address or the system behind it, then turn it on\. Changes made since Dec 25, 3:10 PM are not sent\./)).toBeInTheDocument();
});

test('a 410 says the address is gone', async () => {
  held = [hook(1, { enabled: false, off_reason: 'gone', off_at: '2026-12-25T15:10:00Z' })];
  show(id(1));
  expect(await screen.findByText('The address answered that it is gone (410), so it was turned off.')).toBeInTheDocument();
  expect(screen.getByText(/Edit the address, then turn it on\./)).toBeInTheDocument();
});

test('a webhook turned off by a restore says to check the address before turning it on', async () => {
  held = [hook(1, { enabled: false, off_reason: 'restored', off_at: '2026-12-25T15:10:00Z' })];
  show(id(1));
  expect(await screen.findByText('Turned off when this workspace was restored from a backup.')).toBeInTheDocument();
  expect(screen.getByText(/Check the address, then turn it on\./)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Turn on' })).toHaveClass('primary-action');
});

test('a new secret says the old one keeps working, then shows the new one once', async () => {
  held = [hook(1)];
  mocks.hooks.rotate.mockResolvedValue({ secret: SECRET, old_secret_until: '2026-12-26T22:41:00Z' });
  show(id(1));
  await screen.findByRole('heading', { name: 'Hook 1' });
  menu('Hook 1', 'New secret');
  expect(screen.getByRole('dialog', { name: 'New secret for Hook 1' })).toBeInTheDocument();
  expect(within(dialog()).getByText('The old secret keeps working for 24 hours, so nothing breaks while you change it in your system.')).toBeInTheDocument();
  press('Make new secret', dialog());
  const secret = await within(dialog()).findByRole('textbox', { name: 'Signing secret' });
  expect(secret).toHaveValue(SECRET);
  expect(secret).toHaveFocus();
  expect(within(dialog()).getByText('Shown only once. Put it in your system before Dec 26, 10:41 PM: the old one stops then.')).toBeInTheDocument();
});

test('deleting asks, with Cancel focused, then returns to the list saying so', async () => {
  held = [hook(1), hook(2)];
  mocks.hooks.remove.mockImplementation(async () => { held = [hook(2)]; });
  show(id(1));
  await screen.findByRole('heading', { name: 'Hook 1' });
  menu('Hook 1', 'Delete');
  expect(screen.getByText('Delete this webhook for good? Its deliveries go too. To pause it, turn it off instead.')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Cancel' })).toHaveFocus();
  press('Delete webhook');
  const said = await screen.findByText('Deleted Hook 1.');
  await waitFor(() => expect(said.closest('[role="status"]')).toHaveFocus());
  expect(screen.queryByRole('button', { name: 'Open Hook 1' })).toBeNull();
});

test('each delivery says how it went', async () => {
  held = [hook(1)];
  log = [
    delivery(1, { status: 'queued', attempts: 0, log: [], body: null }),
    delivery(2, { status: 'queued', attempts: 1, log: [{ at: '2026-12-25T10:12:00Z', code: 500, error: null, ms: 90 }], next_attempt_at: '2026-12-25T23:12:00Z', type: 'conversation.customer_replied' }),
    delivery(3, { status: 'sent', type: 'conversation.assigned' }),
    delivery(4, { status: 'failed', reason: 'exhausted', attempts: 8, type: 'conversation.created' }),
    delivery(5, { status: 'failed', reason: 'exhausted', attempts: 1, type: 'webhook.test', conversation: null }),
    delivery(6, { status: 'failed', reason: 'gone' }),
    delivery(7, { status: 'not_sent', reason: 'turned_off' }),
    delivery(8, { status: 'not_sent', reason: 'workspace_locked' }),
    delivery(9, { status: 'not_sent', reason: 'expired' }),
    delivery(0, { status: 'not_sent', reason: 'restored' }),
  ];
  show(id(1));
  const list = await screen.findByRole('list', { name: 'Deliveries' });
  expect([...list.querySelectorAll(':scope > li > button')].map((row) => [row.querySelector('.wh-what')?.textContent, row.querySelector('.wh-state')?.textContent, row.querySelector('.wh-state')?.getAttribute('data-state')])).toEqual([
    ['Status changed #1042', 'Waiting to be sent', 'new'],
    ['Customer replied #1042', 'Answered 500. Trying again at Dec 25, 11:12 PM', 'bad'],
    ['Assigned #1042', 'Sent, answered 200', 'ok'],
    ['Created #1042', 'Failed after 8 tries', 'bad'],
    ['Test', 'Failed after 1 try', 'bad'],
    ['Status changed #1042', 'The address says it is gone', 'bad'],
    ['Status changed #1042', 'Not sent: it was off', 'off'],
    ['Status changed #1042', 'Not sent: the workspace was locked', 'off'],
    ['Status changed #1042', 'Not sent: it waited more than 3 days', 'off'],
    ['Status changed #1042', 'Not sent: the workspace was restored from a backup', 'off'],
  ]);
});

test('an opened delivery shows each try, what was sent, and sends it again', async () => {
  held = [hook(1)];
  log = [delivery(3, { status: 'failed', reason: 'exhausted', attempts: 3, log: [
    { at: '2026-12-25T10:12:00Z', code: null, error: 'timeout', ms: 10000 }, { at: '2026-12-25T10:13:00Z', code: null, error: 'unreachable', ms: 5 },
    { at: '2026-12-25T10:18:00Z', code: null, error: 'redirect', ms: 5 }] })];
  mocks.hooks.resend.mockResolvedValue({ queued: 1 });
  show(id(1));
  const row = await screen.findByRole('button', { name: /Status changed #1042/, expanded: false });
  fireEvent.click(row);
  const open = screen.getByRole('group', { name: /Status changed #1042/ });
  expect([...open.querySelectorAll('.wh-tries li span')].map((each) => each.textContent)).toEqual(['No answer in 10 seconds', 'Could not connect', 'It redirected, which is not followed']);
  expect(within(open).getByRole('region', { name: 'What was sent' })).toHaveTextContent('"type": "conversation.status_changed"');
  expect(within(open).getByRole('link', { name: 'Open #1042' })).toHaveAttribute('href', `/conversations/${id(8)}`);
  press('Send again', open);
  expect(await within(open).findByText('It will be sent again in a few seconds.')).toBeInTheDocument();
  expect(row).toHaveFocus();
  expect(row).toHaveTextContent('Waiting to be sent');
  expect(within(open).queryByRole('button', { name: 'Send again' })).toBeNull();
  expect(mocks.hooks.resend).toHaveBeenCalledWith(id(1), { delivery_ids: [id(3)] }, expect.any(String));
});

test('a delivery not tried yet says nothing was written and offers no resend', async () => {
  held = [hook(1)];
  log = [delivery(1, { status: 'queued', attempts: 0, log: [], body: null })];
  show(id(1));
  fireEvent.click(await screen.findByRole('button', { name: /Status changed #1042/ }));
  expect(screen.getByText('Nothing yet: it is written at the first try.')).toBeInTheDocument();
  expect(screen.queryByRole('heading', { name: 'Tries' })).toBeNull();
  expect(screen.queryByRole('button', { name: 'Send again' })).toBeNull();
});

test('the filter asks once for failed and not sent together, and says when there is nothing', async () => {
  held = [hook(1)];
  show(id(1));
  await screen.findByText('Nothing sent yet. Send a test to see one here.');
  fireEvent.change(screen.getByRole('combobox', { name: 'Show' }), { target: { value: 'failed' } });
  expect(await screen.findByText('Nothing failed in the last 30 days.')).toBeInTheDocument();
  expect(mocks.hooks.deliveries).toHaveBeenCalledWith(id(1), { status: ['failed', 'not_sent'], page: 1 });
  fireEvent.change(screen.getByRole('combobox', { name: 'Show' }), { target: { value: 'queued' } });
  expect(await screen.findByText('Nothing is waiting.')).toBeInTheDocument();
  fireEvent.change(screen.getByRole('combobox', { name: 'Show' }), { target: { value: 'sent' } });
  expect(await screen.findByText('Nothing sent in the last 30 days.')).toBeInTheDocument();
});

test('the pages of the log are 30 rows, and moving puts the focus on the heading', async () => {
  held = [hook(1)];
  mocks.hooks.deliveries.mockImplementation(async (_hook: string, query: { page?: number }) => ({ items: [delivery(query.page ?? 1)], page: query.page ?? 1, has_more: (query.page ?? 1) === 1 }));
  show(id(1));
  const pager = await screen.findByRole('navigation', { name: 'Deliveries' });
  expect(within(pager).getByRole('button', { name: 'Newer' })).toBeDisabled();
  press('Older', pager);
  await waitFor(() => expect(screen.getByRole('heading', { name: 'Deliveries' })).toHaveFocus());
  await waitFor(() => expect(screen.getByRole('button', { name: 'Older' })).toBeDisabled());
  expect(screen.getByRole('button', { name: 'Newer' })).toBeEnabled();
});

test('a delivery that fails while the log reads itself again brings out Send all failed again', async () => {
  held = [hook(1)];
  log = [delivery(3, { status: 'queued', attempts: 0, log: [], body: null })];
  show(id(1));
  await screen.findByRole('button', { name: /Status changed #1042/ });
  expect(screen.queryByRole('button', { name: 'Send all failed again' })).toBeNull();
  log = [delivery(3, { status: 'failed', reason: 'exhausted', attempts: 1 })];
  // The queued row was due, so the log asks again within five seconds.
  expect(await screen.findByRole('button', { name: 'Send all failed again' }, { timeout: 8_000 })).toBeInTheDocument();
  await waitFor(() => expect(mocks.hooks.list.mock.calls.length).toBeGreaterThan(1));
}, 15_000);

test('a webhook that is off offers no resend and says so when the server refuses', async () => {
  held = [hook(1)];
  log = [delivery(3, { status: 'failed', reason: 'exhausted', attempts: 8 })];
  mocks.hooks.resend.mockRejectedValue(new ConflictError('off', { code: 'webhook_off' }));
  show(id(1));
  fireEvent.click(await screen.findByRole('button', { name: 'Send all failed again' }));
  expect(await screen.findByText('Turn it on first, then send again.')).toBeInTheDocument();
});

// Findings of the adversarial review of the web app (#336).
function held2<T>() {
  let release!: (value: T) => void;
  const promise = new Promise<T>((done) => { release = done; });
  return { promise, release };
}
const tried = (at: string) => ({ at, code: 200, error: null, ms: 90 });

test('a delivery sent once and sent again says Sent again once it went, and offers Send again', async () => {
  held = [hook(1)];
  log = [delivery(3, { log: [tried('2026-12-25T10:41:00Z')] })];
  mocks.hooks.resend.mockImplementation(async () => {
    log = [delivery(3, { status: 'queued', attempts: 0, next_attempt_at: '2026-12-26T00:00:00Z', log: [tried('2026-12-25T10:41:00Z')] })];
    return { queued: 1 };
  });
  show(id(1));
  const row = await screen.findByRole('button', { name: /Status changed #1042/ });
  fireEvent.click(row);
  press('Send again', screen.getByRole('group', { name: /Status changed #1042/ }));
  await waitFor(() => expect(row).toHaveTextContent('Waiting to be sent'));
  log = [delivery(3, { log: [tried('2026-12-25T10:41:00Z'), tried('2026-12-26T00:00:00Z')] })];
  await waitFor(() => expect(row).toHaveTextContent('Sent, answered 200'), { timeout: 8_000 });
  expect(within(screen.getByRole('group', { name: /Status changed #1042/ })).getByRole('button', { name: 'Send again' })).toBeInTheDocument();
}, 15_000);

test('a resend that queued nothing promises nothing, and the log is read again', async () => {
  held = [hook(1)];
  log = [delivery(3, { status: 'queued', attempts: 1, next_attempt_at: '2026-12-26T10:00:00Z', log: [{ at: '2026-12-25T23:59:00Z', code: 500, error: null, ms: 90 }] })];
  mocks.hooks.resend.mockResolvedValue({ queued: 0 });
  show(id(1));
  const row = await screen.findByRole('button', { name: /Status changed #1042/ });
  fireEvent.click(row);
  const open = screen.getByRole('group', { name: /Status changed #1042/ });
  const reads = mocks.hooks.deliveries.mock.calls.length;
  press('Send again', open);
  await waitFor(() => expect(mocks.hooks.deliveries.mock.calls.length).toBeGreaterThan(reads));
  expect(screen.queryByText('It will be sent again in a few seconds.')).toBeNull();
  expect(row).toHaveTextContent('Trying again');
  expect(within(open).getByRole('button', { name: 'Send again' })).toBeInTheDocument();
});

test('the log reads itself again when a try more than a minute away comes due', async () => {
  held = [hook(1)];
  log = [delivery(3, { status: 'queued', attempts: 1, next_attempt_at: '2026-12-26T00:01:01Z', log: [{ at: '2026-12-25T23:59:00Z', code: 500, error: null, ms: 90 }] })];
  show(id(1));
  const row = await screen.findByRole('button', { name: /Status changed #1042/ });
  log = [delivery(3)];
  await waitFor(() => expect(row).toHaveTextContent('Sent, answered 200'), { timeout: 8_000 });
}, 15_000);

test('a new secret on its way cannot be dropped: the box stays until it shows it', async () => {
  held = [hook(1)];
  const answer = held2<{ secret: string; old_secret_until: string }>();
  mocks.hooks.rotate.mockReturnValue(answer.promise);
  show(id(1));
  await screen.findByRole('heading', { name: 'Hook 1' });
  menu('Hook 1', 'New secret');
  press('Make new secret', dialog());
  const saving = within(dialog()).getByRole('button', { name: 'Saving…' });
  expect(saving).not.toBeDisabled();
  expect(saving).toHaveAttribute('aria-disabled', 'true');
  press('Cancel', dialog());
  press('Close', dialog());
  fireEvent.keyDown(saving, { key: 'Escape' });
  expect(within(dialog()).getByRole('button', { name: 'Cancel' })).toHaveAttribute('aria-disabled', 'true');
  answer.release({ secret: SECRET, old_secret_until: '2026-12-27T00:00:00Z' });
  expect(await within(dialog()).findByRole('textbox', { name: 'Signing secret' })).toHaveValue(SECRET);
});

test('a webhook on its way cannot be dropped: the box stays until it shows the secret', async () => {
  const answer = held2<{ webhook: Webhook; secret: string }>();
  mocks.hooks.create.mockReturnValue(answer.promise);
  show();
  fireEvent.click(await screen.findByRole('button', { name: 'Add webhook' }));
  type('Address (URL)', 'https://hooks.example.com/1');
  press('Add webhook', dialog());
  const saving = within(dialog()).getByRole('button', { name: 'Saving…' });
  expect(saving).not.toBeDisabled();
  expect(saving).toHaveAttribute('aria-disabled', 'true');
  press('Cancel', dialog());
  press('Close', dialog());
  fireEvent.keyDown(saving, { key: 'Escape' });
  expect(screen.queryByText('Discard what you typed?')).toBeNull();
  expect(dialog()).toBeInTheDocument();
  answer.release({ webhook: hook(1), secret: SECRET });
  expect(await within(dialog()).findByRole('textbox', { name: 'Signing secret' })).toHaveValue(SECRET);
});

test('Cancel on a question puts the focus back on the menu', async () => {
  held = [hook(1, { waiting: 3 })];
  show(id(1));
  await screen.findByRole('heading', { name: 'Hook 1' });
  for (const item of ['Delete', 'Turn off']) {
    menu('Hook 1', item);
    press('Cancel');
    expect(screen.getByRole('button', { name: 'Actions for Hook 1' })).toHaveFocus();
  }
});

test('after turning off or on, the line that says so takes the focus', async () => {
  held = [hook(1, { waiting: 3 })];
  mocks.hooks.change.mockImplementation(async (_hook: string, value: { enabled: boolean }) => {
    held = [hook(1, value.enabled ? {} : { enabled: false, off_reason: 'person' })];
    return held[0]!;
  });
  show(id(1));
  await screen.findByRole('heading', { name: 'Hook 1' });
  menu('Hook 1', 'Turn off');
  press('Turn off', screen.getByRole('group', { name: 'Turn off Hook 1' }));
  const off = await screen.findByText('Off. Changes made while it is off are not sent.');
  await waitFor(() => expect(off.closest('p')).toHaveFocus());
  press('Turn on', off.closest('p')!);
  const on = await screen.findByText('On. Changes from now on are sent.');
  await waitFor(() => expect(on.closest('p')).toHaveFocus());
});

test('a change made elsewhere puts the focus on Reload, and Reload on the address', async () => {
  held = [hook(1)];
  mocks.hooks.change.mockRejectedValue(new ConflictError('changed', { code: 'changed_elsewhere' }));
  show();
  await screen.findByRole('button', { name: 'Open Hook 1' });
  menu('Hook 1', 'Edit');
  type('Name (optional)', 'Other');
  press('Save', dialog());
  await waitFor(() => expect(within(dialog()).getByRole('button', { name: 'Reload' })).toHaveFocus());
  press('Reload', dialog());
  await waitFor(() => expect(within(dialog()).getByLabelText('Address (URL)')).toHaveFocus());
});

test('a test Colliedesk could not send does not blame the address', async () => {
  held = [hook(1)];
  mocks.hooks.test.mockResolvedValue({ delivery: delivery(2, { type: 'webhook.test', status: 'failed', log: [{ at: '2026-12-25T10:41:00Z', code: null, error: 'internal', ms: 0 }] }) });
  show(id(1));
  await screen.findByRole('heading', { name: 'Hook 1' });
  press('Send test');
  expect(await screen.findByText('Colliedesk could not send it. Try again in a moment.')).toBeInTheDocument();
});

test('the empty log of a webhook that is off does not ask for a test it cannot send', async () => {
  held = [hook(1, { enabled: false, off_reason: 'person' })];
  show(id(1));
  expect(await screen.findByText('Nothing sent yet.')).toBeInTheDocument();
});

test('a failed test is not something to send all again', async () => {
  held = [hook(1)];
  log = [delivery(3, { type: 'webhook.test', conversation: null, status: 'failed', reason: 'exhausted' })];
  show(id(1));
  await screen.findByRole('button', { name: /Test/ });
  await waitFor(() => expect(mocks.hooks.deliveries).toHaveBeenCalledWith(id(1), { status: ['failed', 'not_sent'], page: 1 }));
  expect(screen.queryByRole('button', { name: 'Send all failed again' })).toBeNull();
});

test('without the customer replies no message text is asked for, whatever was ticked', async () => {
  mocks.hooks.create.mockResolvedValue({ webhook: hook(1), secret: SECRET });
  show();
  fireEvent.click(await screen.findByRole('button', { name: 'Add webhook' }));
  type('Address (URL)', 'https://hooks.example.com/1');
  fireEvent.click(within(dialog()).getByRole('checkbox', { name: 'Include what the customer wrote' }));
  fireEvent.click(within(dialog()).getByRole('checkbox', { name: 'The customer replies' }));
  press('Add webhook', dialog());
  await waitFor(() => expect(mocks.hooks.create).toHaveBeenCalledWith(expect.objectContaining({ include_message: false }), expect.any(String)));
});

test('a sandbox asks the server for no webhook', async () => {
  mocks.api.me.mockResolvedValue(me('admin', { sandbox: true }));
  show();
  await screen.findByText('A sandbox sends nothing out. Add webhooks in your real workspace.');
  expect(mocks.hooks.list).not.toHaveBeenCalled();
});

test('the answer to a test does not replace what was said after it', async () => {
  held = [hook(1)];
  const answer = held2<{ delivery: WebhookDelivery }>();
  mocks.hooks.test.mockReturnValue(answer.promise);
  mocks.hooks.change.mockImplementation(async () => { held = [hook(1, { enabled: false, off_reason: 'person' })]; return held[0]!; });
  show(id(1));
  await screen.findByRole('heading', { name: 'Hook 1' });
  press('Send test');
  menu('Hook 1', 'Turn off');
  await screen.findByText('Off. Changes made while it is off are not sent.');
  answer.release({ delivery: delivery(2, { type: 'webhook.test' }) });
  await waitFor(() => expect(mocks.hooks.list.mock.calls.length).toBeGreaterThan(2));
  expect(screen.getByText('Off. Changes made while it is off are not sent.')).toBeInTheDocument();
  expect(screen.queryByText(/^It arrived/)).toBeNull();
});
