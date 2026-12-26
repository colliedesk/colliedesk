import { render, screen, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { permissionsOf } from '../../test-roles';
import { SettingsNav } from './settings-nav';
import type { Shown } from './settings-nav';

afterEach(() => { delete (Element.prototype as { scrollIntoView?: unknown }).scrollIntoView; });

const everything: Shown = { general: true, team: true, channels: true, savedReplies: true, exportData: true, billing: true, importData: true, ai: true, agents: true, conversations: true, invites: true, roles: true, tags: true };
const links = (nav: HTMLElement) => within(nav).getAllByRole('link').map((link) => [link.textContent, link.getAttribute('href')]);

// On a narrow screen the nav is one sideways row; the page's own link is brought into it, also when the
// links before it arrive later (the workspace pages show once who is signed in is known).
test('the current page is brought into the row again when links appear before it', () => {
  const scrolled = vi.fn();
  Element.prototype.scrollIntoView = scrolled;
  const few: Shown = { general: false, team: false, channels: true, savedReplies: true, exportData: false, billing: false };
  const { rerender } = render(<SettingsNav page="/settings/channels" shown={few} />);
  const calls = scrolled.mock.calls.length;
  rerender(<SettingsNav page="/settings/channels" shown={{ ...few, general: true, team: true, ai: true }} />);
  expect(scrolled.mock.calls.length).toBeGreaterThan(calls);
  expect(scrolled.mock.contexts.at(-1)).toHaveTextContent('Channels');
});

// What each row of the menu says and opens, as the design lists it: thirteen items and one reserved, no sub-items.
const rowsOf = (nav: HTMLElement) => [...nav.querySelectorAll(':scope > div > ul > li > a')].map((link) =>
  [link.querySelector('.settings-nav-label')?.textContent, link.getAttribute('href'), link.querySelector('.settings-nav-tag')?.textContent ?? null]);

test('the menu is the thirteen items and the reserved one of the design, grouped, with no sub-items', () => {
  render(<SettingsNav page="/settings/account" shown={everything} />);
  const nav = screen.getByRole('navigation', { name: 'Settings sections' });
  expect(rowsOf(nav)).toEqual([
    ['Account', '/settings/account', null],
    ['General', '/settings/general', null], ['Members', '/settings/members', null], ['Channels', '/settings/channels', null], ['Help chat', '/settings/help-chat', null],
    ['Response targets', '/settings/targets', null],
    ['AI & agents', '/settings/ai', null], ['Saved replies', '/settings/saved-replies', null], ['Tags', '/settings/tags', null], ['Rules', '/settings/rules', null], ['Conversation fields', '/settings/fields', null], ['Webhooks', '/settings/webhooks', null],
    ['Data', '/settings/data', null], ['Plan and billing', '/settings/billing', null],
  ]);
  expect(within(nav).getByText('Workspace')).toBeInTheDocument();
  expect(within(nav).getByText('Data and billing')).toBeInTheDocument();
  expect(within(nav).getByRole('link', { name: 'Account' })).toHaveAttribute('aria-current', 'page');
  // The tag is a word after the label, not run into it.
  expect(within(nav).getByRole('link', { name: 'Conversation fields' })).toHaveAttribute('href', '/settings/fields');
  // No item is a section of another page, and no item lists pages under it.
  expect(links(nav).filter(([, href]) => href?.includes('#'))).toEqual([]);
  expect(nav.querySelectorAll('ul ul')).toHaveLength(0);
});

// Roles is part of Members and a channel's type home is part of Channels: each keeps its menu item marked as where the person is.
test('a role page keeps Members current, and a channel page keeps Channels current', () => {
  const { unmount } = render(<SettingsNav page="/settings/roles" shown={everything} />);
  expect(screen.getByRole('link', { name: 'Members' })).toHaveAttribute('aria-current', 'page');
  unmount();
  render(<SettingsNav page="/settings/channels/type/email" shown={everything} />);
  expect(screen.getByRole('link', { name: 'Channels' })).toHaveAttribute('aria-current', 'page');
});

// A page shows in the nav only when the person can see one of its sections, as sections did before.
test('a page whose every section the person cannot see is not in the nav', () => {
  render(<SettingsNav page="/settings/account" shown={{ general: false, team: false, channels: false, savedReplies: false, exportData: false, billing: false, importData: false, ai: false, agents: false, conversations: false, invites: false, roles: false }} />);
  const nav = screen.getByRole('navigation', { name: 'Settings sections' });
  expect(links(nav)).toEqual([['Account', '/settings/account']]);
  expect(within(nav).queryByText('Data and billing')).not.toBeInTheDocument();
});

test('General shows for conversation numbers alone, AI & agents for agent tokens alone, Data for the export alone', () => {
  render(<SettingsNav page="/settings/account" shown={{ general: false, team: false, channels: false, savedReplies: false, exportData: true, billing: false, importData: false, ai: false, agents: true, conversations: true }} />);
  const nav = screen.getByRole('navigation', { name: 'Settings sections' });
  expect(rowsOf(nav).map(([label]) => label)).toEqual(['Account', 'General', 'Response targets', 'AI & agents', 'Conversation fields', 'Data']);
});

// The help center's settings are in Knowledge base → Settings: the right to read the help center no longer puts General in the menu.
test('General does not show for the help center alone', () => {
  render(<SettingsNav page="/settings/account" shown={{ general: false, team: false, channels: false, savedReplies: false, exportData: false, billing: false, conversations: false, helpCenter: true } as Shown} />);
  expect(links(screen.getByRole('navigation', { name: 'Settings sections' })).map(([label]) => label)).toEqual(['Account']);
});

// What each role sees, from its permissions: an Agent has no workspace settings, no data and no billing.
function menuFor(role: 'admin' | 'agent', extra: Record<string, unknown> = {}) {
  const client = new QueryClient();
  client.setQueryData(['me'], { permissions: permissionsOf(role) });
  for (const [key, value] of Object.entries(extra)) client.setQueryData(JSON.parse(key), value);
  return render(<QueryClientProvider client={client}><SettingsNav page="/settings/account" shown={{ ...everything, billing: role === 'admin' }} /></QueryClientProvider>);
}
test('an admin sees every item and an agent everything but Data and Plan and billing', () => {
  const admin = menuFor('admin');
  expect(rowsOf(screen.getByRole('navigation', { name: 'Settings sections' })).map(([label, href]) => [label, href])).toEqual([
    ['Account', '/settings/account'], ['General', '/settings/general'], ['Members', '/settings/members'], ['Channels', '/settings/channels'], ['Help chat', '/settings/help-chat'], ['Response targets', '/settings/targets'],
    ['AI & agents', '/settings/ai'], ['Saved replies', '/settings/saved-replies'], ['Tags', '/settings/tags'], ['Rules', '/settings/rules'], ['Conversation fields', '/settings/fields'], ['Webhooks', '/settings/webhooks'], ['Data', '/settings/data'], ['Plan and billing', '/settings/billing'],
  ]);
  admin.unmount();
  menuFor('agent');
  expect(rowsOf(screen.getByRole('navigation', { name: 'Settings sections' })).map(([label, href]) => [label, href])).toEqual([
    ['Account', '/settings/account'], ['General', '/settings/general'], ['Members', '/settings/members'], ['Channels', '/settings/channels'], ['Help chat', '/settings/help-chat'], ['Response targets', '/settings/targets'],
    ['AI & agents', '/settings/ai'], ['Saved replies', '/settings/saved-replies'], ['Tags', '/settings/tags'], ['Rules', '/settings/rules'], ['Conversation fields', '/settings/fields'],
  ]);
});

// Help chat is a page of its own (#405): on it, it alone is current; on a channel page Channels is, never Help chat.
test('Help chat is current on its own page only, and Channels on the channel pages', () => {
  const { unmount } = render(<SettingsNav page="/settings/help-chat" shown={everything} />);
  expect(screen.getByRole('link', { name: 'Help chat' })).toHaveAttribute('aria-current', 'page');
  expect(screen.getByRole('link', { name: 'Channels' })).not.toHaveAttribute('aria-current');
  unmount();
  render(<SettingsNav page="/settings/channels" shown={everything} />);
  expect(screen.getByRole('link', { name: 'Channels' })).toHaveAttribute('aria-current', 'page');
  expect(screen.getByRole('link', { name: 'Help chat' })).not.toHaveAttribute('aria-current');
});

// One dot on Channels when a channel that was working has a problem; none for a workspace with no channel yet, nor for a
// channel still being set up, which the server also reports as needing attention.
const listed = (...items: unknown[]) => ({ types: [], items });
const row = (state: string, reason: string | null, lastInbound: string | null) => ({ id: 'c1', type: 'email', name: 'Support', status: { state, reason_code: reason }, last_inbound_at: lastInbound });
const dotOf = (name: string) => within(screen.getByRole('link', { name: new RegExp(`^${name}`) })).queryByRole('img');
test('a new workspace has no channel and no dot on Channels', () => {
  menuFor('admin', { '["channels","counts"]': listed() });
  expect(dotOf('Channels')).toBeNull();
});

test('a channel still in setup does not put a dot on Channels, though the server says it needs attention', () => {
  menuFor('admin', { '["channels","counts"]': listed(row('needs_attention', 'no_origins', null), row('needs_attention', 'ai_chat_off', null)) });
  expect(dotOf('Channels')).toBeNull();
});

test('a channel that was working and now fails puts one dot on Channels, and one that works none', () => {
  const { unmount } = menuFor('admin', { '["channels","counts"]': listed(row('needs_attention', 'cannot_send', '2026-11-10T08:00:00Z'), row('needs_attention', 'gmail_broken', null)) });
  expect(dotOf('Channels')).toHaveAccessibleName('A channel needs attention');
  expect(screen.getAllByRole('img', { name: 'A channel needs attention' })).toHaveLength(1);
  unmount();
  menuFor('admin', { '["channels","counts"]': listed(row('working', null, '2026-11-10T08:00:00Z')) });
  expect(dotOf('Channels')).toBeNull();
});

test('Plan and billing shows a dot only when a payment failed', () => {
  const { unmount } = menuFor('admin', { '["billing"]': { status: 'past_due' } });
  expect(dotOf('Plan and billing')).toHaveAccessibleName('The last payment failed');
  unmount();
  menuFor('admin', { '["billing"]': { status: 'active' } });
  expect(dotOf('Plan and billing')).toBeNull();
});

// On a phone the nav is a list of its own (/settings) and each page goes back to it, as the inbox list does
// with a conversation: every page carries the way back, which the phone layout shows instead of the nav.
test('every settings page carries a way back to the list of pages, and the list itself does not', () => {
  const { unmount } = render(<SettingsNav page="/settings/members" shown={everything} />);
  expect(screen.getByRole('link', { name: 'All settings' })).toHaveAttribute('href', '/settings');
  expect(screen.getByRole('navigation', { name: 'Settings sections' })).not.toHaveClass('settings-nav-index');
  unmount();
  render(<SettingsNav page="/settings" shown={everything} />);
  expect(screen.queryByRole('link', { name: 'All settings' })).not.toBeInTheDocument();
  expect(screen.getByRole('navigation', { name: 'Settings sections' })).toHaveClass('settings-nav-index');
});

// Tags shows to whoever may read tags: an Agent sees the list, and Rename and Delete only with the permissions for them.
test('Tags shows for a role that reads tags and not for one that does not', () => {
  const client = new QueryClient();
  client.setQueryData(['me'], { permissions: ['tags:read'] });
  const { unmount } = render(<QueryClientProvider client={client}><SettingsNav page="/settings/tags" shown={everything} /></QueryClientProvider>);
  expect(screen.getByRole('link', { name: 'Tags' })).toHaveAttribute('aria-current', 'page');
  unmount();
  client.setQueryData(['me'], { permissions: ['conversations:read'] });
  render(<QueryClientProvider client={client}><SettingsNav page="/settings/account" shown={everything} /></QueryClientProvider>);
  expect(screen.queryByRole('link', { name: 'Tags' })).not.toBeInTheDocument();
});
