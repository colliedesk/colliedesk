import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';
import { beforeAll, expect, test, vi } from 'vitest';
import type { ComponentProps } from 'react';
import type { Conversation, SetupProgress } from '../../api/schemas';
import { permissionsOf } from '../../test-roles';
import { InboxPage } from './inbox-page';
import { inboxStartPart } from './inbox-start-part';

// When the centre pane of the inbox offers the next step (#267): only for a brand-new workspace whose list loaded,
// on its first page, unfiltered, with nothing open, once the setup progress and the session are read. Every other
// state keeps the pane as it was, so a failed, loading or narrowed list is never taken for a new workspace.
vi.stubGlobal('fetch', vi.fn(() => new Promise<Response>(() => {})));
beforeAll(async () => {
  inboxStartPart.preload();
  await import('./inbox-start');
});

const setup = { steps: [{ key: 'email', name: 'email', state: 'none', detail: null }, { key: 'import', name: 'import', state: 'none', detail: null }],
  complete: false, recommended: null } as unknown as SetupProgress;
const me = { permissions: permissionsOf('admin') };
const row = { id: '11111111-1111-4111-8111-111111111111', subject: 'Order 142', contact_name: 'Ana', status: 'open', priority: 'normal', tags: [], updated_at: '2026-11-29T08:00:00Z' } as unknown as Conversation;

function show(props: Partial<ComponentProps<typeof InboxPage>>) {
  const client = new QueryClient();
  client.setQueryData(['me'], { timezone: 'UTC', permissions: me.permissions, plan: null });
  client.setQueryData(['public-config'], { billing: { enabled: false } });
  render(<QueryClientProvider client={client}><InboxPage conversations={[]} start={{ setup, me, step: 'email' }} {...props} /></QueryClientProvider>);
}
const pane = () => screen.queryByRole('region', { name: 'Get started' });

test('a brand-new workspace: the list says so in one line, the centre pane leads to email, with no composer or details', () => {
  show({});
  expect(within(screen.getByRole('region', { name: 'Conversation list' })).getByText('No conversations yet')).toBeInTheDocument();
  expect(within(pane()!).getByRole('link', { name: 'Connect your support email' })).toHaveAttribute('href', '/setup/email');
  expect(screen.queryByText('Nothing to open here.')).not.toBeInTheDocument();
  expect(screen.queryByRole('textbox', { name: /message body/i })).not.toBeInTheDocument();
  expect(screen.queryByRole('complementary', { name: /conversation details/i })).not.toBeInTheDocument();
  expect(document.querySelector('.inbox-shell')).toHaveAttribute('data-start', 'true');
});

test.each([
  ['the list is loading', { loading: true }],
  ['the list failed', { failed: true }],
  ['the list is filtered', { filtered: true }],
  ['the Open view is caught up', { nothingOpen: true }],
  ['a later page is on screen', { page: 2 }],
  ['a conversation is open', { selected: row, conversations: [] as Conversation[] }],
  ['the address names a conversation', { threadOpen: true }],
  ['the list has conversations', { conversations: [row] }],
  ['Mentions is the list', { otherList: { label: 'Mentions', content: null } }],
] as const)('no pane when %s', (_state, props) => {
  show(props as Partial<ComponentProps<typeof InboxPage>>);
  expect(pane()).not.toBeInTheDocument();
  expect(document.querySelector('.inbox-shell')).not.toHaveAttribute('data-start');
});

test('while the setup progress is on its way the pane keeps "Nothing to open here." and nothing that could change', () => {
  show({ start: { me, step: undefined } });
  expect(screen.getByText('Nothing to open here.')).toBeInTheDocument();
  expect(pane()).not.toBeInTheDocument();
  expect(screen.queryByRole('link')).not.toBeInTheDocument();
});

test('a setup progress that failed to load leaves the inbox as it is, with no error of its own', () => {
  show({ start: { setup: undefined, me, step: undefined } });
  expect(screen.getByText('Nothing to open here.')).toBeInTheDocument();
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
});

test('until the session is read the pane does not guess what the person may do', () => {
  show({ start: { setup, me: undefined, step: 'email' } });
  expect(pane()).not.toBeInTheDocument();
  expect(screen.getByText('Nothing to open here.')).toBeInTheDocument();
});
