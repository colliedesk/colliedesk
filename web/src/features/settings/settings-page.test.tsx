import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { SettingsPage } from './settings-page';
import { SessionsSection } from './sessions-section';

test('surfaces a failed revoke operation', () => {
  render(<SettingsPage page="members" sessions={[]} timezone="UTC" error="The revoke failed." />);
  expect(screen.getByRole('alert')).toHaveTextContent('The revoke failed.');
});

// Agent tokens are listed in AI & agents (ai-agents-sections.tsx), with the same rows as before.
test('a revoked or expired session is not listed, so it cannot be revoked again', () => {
  const base = { agent_id: '55555555-5555-4555-8555-555555555555', agent_email: 'sam@example.com', agent_name: 'Sam', label: 'Chrome', token: null, role: null, permissions: [], current: false, created_at: '2026-10-14T00:00:00Z', last_seen_at: '2026-10-14T00:00:00Z' };
  const future = new Date(Date.now() + 600_000).toISOString();
  render(<SettingsPage page="account" timezone="UTC" sessions={[
    { ...base, id: '11111111-1111-4111-8111-111111111111', label: 'Active device', expires_at: future, revoked_at: null },
    { ...base, id: '22222222-2222-4222-8222-222222222222', label: 'Revoked device', expires_at: future, revoked_at: '2026-10-14T00:01:00Z' },
    { ...base, id: '33333333-3333-4333-8333-333333333333', label: 'Old device', expires_at: new Date(Date.now() - 1000).toISOString(), revoked_at: null },
  ]} />);
  const sessions = screen.getByRole('region', { name: 'Sessions' });
  const row = (label: string) => within(sessions).getByText(label).closest('article') as HTMLElement;
  expect(row('Active device')).toHaveTextContent('Active');
  expect(within(sessions).queryByText('Revoked device')).not.toBeInTheDocument();
  expect(within(sessions).queryByText('Old device')).not.toBeInTheDocument();
  expect(within(sessions).getAllByRole('button', { name: 'Revoke' })).toHaveLength(1);
});
