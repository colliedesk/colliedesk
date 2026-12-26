import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render as renderInPage, screen, within } from '@testing-library/react';
import type { ReactElement, ReactNode } from 'react';
import { expect, test, vi } from 'vitest';
import type { EmailChannelSettings } from '../../api/schemas';
import { EmailChannelSection } from './email-channel-section';
import { SettingsEditsProvider } from './settings-edits';

const disconnected: EmailChannelSettings = {
  channel: null,
  inbound_url: 'https://desk.example.com/api/v1/channels/email/inbound',
  smtp: { configured: false, host: '', port: 587, starttls: true, authenticated: false },
  from_policy: 'verified',
  sending_from: null,
  hosted_address: null,
  kb_address: null,
  kb_address_drops: null,
  domain_verification: 'txt',
  sending_pause: null,
  gmail: { available: true, missing_settings: [], off_reason: null, redirect_uri: 'https://desk.example.com/api/v1/channels/email/gmail/callback', connection: null, reads_inbox: false, inbox: null },
  microsoft: {
    available: false, missing_settings: [], off_reason: 'not_set_up',
    redirect_uri: 'https://desk.example.com/api/v1/channels/email/microsoft/callback',
    admin_consent_redirect_uri: 'https://desk.example.com/api/v1/channels/email/microsoft/admin-consent',
    admin_consent_url: null, large_attachment_bytes: 3145728, server_credentials_refused: false, connection: null,
  },
  mail_through_mailbox: false, forwarding_check: { available: false, sent_at: null, arrived_at: null },
  answers_before_forwarding: 'colliedesk',
  mail_switch: { imported: false, mailboxes: [] },
};
const connected: EmailChannelSettings = {
  ...disconnected,
  channel: {
    support_address: 'support@example.com', sender_name: 'Acme Support', secret_set: true, secret_rotated_at: '2026-10-14T09:00:00Z',
    domain: 'example.com', domain_verified_at: null, dns_record_name: '_colliedesk.example.com', dns_record_value: 'colliedesk-verification=abc123', dns_records: [], dns_records_expired_at: null,
    created_at: '2026-10-14T08:00:00Z', updated_at: '2026-10-14T09:00:00Z',
  },
  sending_from: 'reply+…@mail.colliedesk.example',
  smtp: { configured: true, host: 'smtp.example.net', port: 587, starttls: true, authenticated: true },
};

// The Gmail block reads the public config to know whether it runs on Colliedesk Cloud; here it is self-hosted.
function render(ui: ReactElement) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  client.setQueryData(['public-config'], { cloud_sign_in: { enabled: false, publishable_key: null }, billing: { enabled: false }, product_analytics: { enabled: false, key: null, host: null, realm: null } });
  return renderInPage(ui, { wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}><SettingsEditsProvider>{children}</SettingsEditsProvider></QueryClientProvider> });
}

test('connects a support address and shows the inbound URL', () => {
  const onSave = vi.fn();
  render(<EmailChannelSection settings={disconnected} timezone="UTC" canManage onSave={onSave} />);
  expect(screen.getByRole('textbox', { name: /inbound url/i })).toHaveValue(disconnected.inbound_url);
  expect(screen.getByText(/outgoing email is not configured/i)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /disconnect email/i })).not.toBeInTheDocument();
  fireEvent.change(screen.getByRole('textbox', { name: /support address/i }), { target: { value: 'help@example.com' } });
  fireEvent.click(screen.getByRole('button', { name: /save support address/i }));
  expect(onSave).toHaveBeenCalledWith('help@example.com');
});

test('shows the sender name customers see and saves a new one', () => {
  const onSaveSenderName = vi.fn();
  render(<EmailChannelSection settings={connected} timezone="UTC" canManage onSaveSenderName={onSaveSenderName} />);
  const field = screen.getByRole('textbox', { name: 'Sender name' });
  expect(field).toHaveValue('Acme Support');
  expect(field).toHaveAccessibleDescription(/customers see it in the from line/i);
  fireEvent.change(field, { target: { value: '  Colliedesk Support ' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(onSaveSenderName).toHaveBeenCalledWith('Colliedesk Support');
});

test('a teammate who is not an admin reads the sender name without editing it', () => {
  render(<EmailChannelSection settings={connected} timezone="UTC" canManage={false} />);
  expect(screen.queryByRole('textbox', { name: 'Sender name' })).not.toBeInTheDocument();
  expect(screen.getByText('Acme Support')).toBeInTheDocument();
});

test('asks for a sender name only once a support address is connected', () => {
  render(<EmailChannelSection settings={disconnected} timezone="UTC" canManage />);
  expect(screen.queryByRole('textbox', { name: 'Sender name' })).not.toBeInTheDocument();
});

test('rotates the inbound secret, shows it once and disconnects', () => {
  const onRotate = vi.fn();
  const onDisconnect = vi.fn();
  const { rerender } = render(<EmailChannelSection settings={connected} timezone="UTC" canManage onRotate={onRotate} onDisconnect={onDisconnect} />);
  expect(screen.getByRole('textbox', { name: /support address/i })).toHaveValue('support@example.com');
  expect(screen.getByText(/smtp\.example\.net:587/)).toBeInTheDocument();
  expect(screen.queryByRole('textbox', { name: /inbound secret/i })).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: /rotate inbound secret/i }));
  expect(onRotate).toHaveBeenCalled();
  rerender(<EmailChannelSection settings={connected} timezone="UTC" canManage createdSecret="key.secret" onRotate={onRotate} onDisconnect={onDisconnect} />);
  expect(screen.getByRole('textbox', { name: /inbound secret/i })).toHaveValue('key.secret');
  fireEvent.click(screen.getByRole('button', { name: /disconnect email/i }));
  expect(onDisconnect).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Yes, disconnect' }));
  expect(onDisconnect).toHaveBeenCalled();
});

test('disconnecting asks first, says what stops, and can be cancelled', () => {
  const onDisconnect = vi.fn();
  render(<EmailChannelSection settings={connected} timezone="UTC" canManage onDisconnect={onDisconnect} />);
  fireEvent.click(screen.getByRole('button', { name: /disconnect email/i }));
  const question = screen.getByRole('group', { name: 'Disconnect email?' });
  expect(question).toHaveTextContent('mail sent to support@example.com stops arriving. Conversations stay; their replies leave from the default mailbox');
  expect(within(question).getByRole('button', { name: 'Cancel' })).toHaveFocus();
  fireEvent.click(within(question).getByRole('button', { name: 'Cancel' }));
  expect(onDisconnect).not.toHaveBeenCalled();
  expect(screen.getByRole('button', { name: /disconnect email/i })).toHaveFocus();
});

test('offers to create the first secret when none is set', () => {
  render(<EmailChannelSection settings={{ ...connected, channel: { ...connected.channel!, secret_set: false, secret_rotated_at: null } }} timezone="UTC" canManage />);
  expect(screen.getByRole('button', { name: /create inbound secret/i })).toBeInTheDocument();
});

test('agents see the channel read-only', () => {
  render(<EmailChannelSection settings={connected} timezone="UTC" canManage={false} />);
  expect(screen.getByText('support@example.com')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /save support address/i })).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /rotate inbound secret/i })).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /disconnect email/i })).not.toBeInTheDocument();
});

test('shows the DNS record to verify the domain and the current sender', () => {
  const onVerifyDomain = vi.fn();
  const { rerender } = render(<EmailChannelSection settings={connected} timezone="UTC" canManage onVerifyDomain={onVerifyDomain} />);
  expect(screen.getByRole('textbox', { name: /txt record name/i })).toHaveValue('_colliedesk.example.com');
  expect(screen.getByRole('textbox', { name: /txt record value/i })).toHaveValue('colliedesk-verification=abc123');
  expect(screen.getByText(/replies are sent from reply\+…@mail\.colliedesk\.example/i)).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: /verify domain/i }));
  expect(onVerifyDomain).toHaveBeenCalled();
  const verified = { ...connected, sending_from: 'support@example.com', channel: { ...connected.channel!, domain_verified_at: '2026-10-14T10:00:00Z' } };
  rerender(<EmailChannelSection settings={verified} timezone="UTC" canManage onVerifyDomain={onVerifyDomain} />);
  expect(screen.getByText(/example\.com verified/i)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /verify domain/i })).not.toBeInTheDocument();
});

test('warns when replies cannot be emailed', () => {
  render(<EmailChannelSection settings={{ ...connected, sending_from: null }} timezone="UTC" canManage />);
  expect(screen.getByRole('status')).toHaveTextContent(/replies cannot be emailed yet/i);
});

const hosted: EmailChannelSettings = { ...connected, hosted_address: 'support@acme.colliedesk.com' };

test('shows the hosted forwarding address with a copy button and the Gmail and Outlook steps', async () => {
  const writeText = vi.fn().mockResolvedValue(undefined);
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
  render(<EmailChannelSection settings={hosted} timezone="UTC" canManage workspaceSlug="acme" />);
  expect(screen.getByRole('textbox', { name: /forwarding address/i })).toHaveValue('support@acme.colliedesk.com');
  fireEvent.click(screen.getByRole('button', { name: /copy forwarding address/i }));
  expect(writeText).toHaveBeenCalledWith('support@acme.colliedesk.com');
  expect(await screen.findByText(/copied/i)).toBeInTheDocument();
  // The Gmail and Outlook steps are one line and a link; the email channel guide holds every step.
  expect(screen.getByText('Set up forwarding in Gmail or Outlook.')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'About Forwarding steps' })).toHaveAccessibleDescription('Step-by-step for Gmail, Google Workspace and Microsoft 365.');
  expect(screen.queryByRole('textbox', { name: /inbound url/i })).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /rotate inbound secret/i })).not.toBeInTheDocument();
});

test('names the knowledge base address in a quiet line below the forwarding address', () => {
  render(<EmailChannelSection settings={{ ...hosted, kb_address: 'kb@acme.colliedesk.com' }} timezone="UTC" canManage workspaceSlug="acme" />);
  expect(screen.getByText('Forward or BCC a mail to kb@acme.colliedesk.com to save it as a draft article.')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'About Knowledge base address' }))
    .toHaveAccessibleDescription('Only mail from a teammate who can write articles, sent from an address their mail provider signs, becomes a draft. Other mail is dropped.');
});

// A row of mail to the knowledge base address dropped over an hourly cap (kb_address_drops), at 14:58 UTC on Dec 10.
const drop = (over: Partial<NonNullable<EmailChannelSettings['kb_address_drops']>[number]> = {}) => ({
  reason: 'sender_hourly_cap' as const, sender: { id: '11111111-1111-4111-8111-111111111111', name: 'Linh Trần' }, limit: 20, count: 3,
  first_at: '2026-12-10T14:05:00Z', last_at: '2026-12-10T14:58:00Z', ...over,
});
const withKB = (drops: EmailChannelSettings['kb_address_drops']): EmailChannelSettings => ({ ...hosted, kb_address: 'kb@acme.colliedesk.com', kb_address_drops: drops });
const dropsHeading = 'Mail to this address that was not kept';

test('nothing dropped from the knowledge base address shows no block at all', () => {
  render(<EmailChannelSection settings={withKB([])} timezone="UTC" canManage workspaceSlug="acme" />);
  expect(screen.getByText(/to save it as a draft article/)).toBeInTheDocument();
  expect(screen.queryByRole('region', { name: dropsHeading })).not.toBeInTheDocument();
  cleanup();
  render(<EmailChannelSection settings={withKB(null)} timezone="UTC" canManage workspaceSlug="acme" />);
  expect(screen.queryByRole('region', { name: dropsHeading })).not.toBeInTheDocument();
});

test('mail dropped over an hourly cap lists who, how many, which limit and when, with the next step', () => {
  render(<EmailChannelSection settings={withKB([drop(), drop({ reason: 'workspace_hourly_cap', sender: { id: '22222222-2222-4222-8222-222222222222', name: 'Marco Rossi' }, limit: 100, count: 1, last_at: '2026-12-10T13:12:00Z' })])}
    timezone="Asia/Ho_Chi_Minh" canManage={false} workspaceSlug="acme" />);
  const block = screen.getByRole('region', { name: dropsHeading });
  const rows = within(within(block).getByRole('list')).getAllByRole('listitem');
  expect(rows.map((row) => row.textContent)).toEqual([
    'Dec 10, 9:58 PMLinh Trần: 3 messages, over 20 an hour from one sender',
    'Dec 10, 8:12 PMMarco Rossi: 1 message, the workspace was over 100 an hour',
  ]);
  // The time is the agent's own; its title has the full stamp with the zone.
  const time = within(rows[0]).getByText('Dec 10, 9:58 PM');
  expect(time).toHaveAttribute('datetime', '2026-12-10T14:58:00Z');
  expect(time.getAttribute('title')).toMatch(/Dec 10, 2026.*9:58/);
  expect(within(block).getByText('The server’s operator can raise these limits.')).toBeInTheDocument();
  const tip = within(block).getByRole('button', { name: `About ${dropsHeading}` });
  fireEvent.click(tip);
  expect(within(block).getByRole('link', { name: 'Learn more' })).toHaveAttribute('href', 'https://colliedesk.com/docs/knowledge-base#save-a-mail-as-a-draft-article');
  expect(within(block).queryByRole('button', { name: /show all/i })).not.toBeInTheDocument();
});

test('a member whose account is gone reads as Former teammate, and big numbers and long names keep their commas and wrap', () => {
  const long = 'Bartholomew_Featherstonehaughwellingtonsmythe-Chomondeley';
  render(<EmailChannelSection settings={withKB([drop({ sender: null, count: 2048 }), drop({ reason: 'workspace_hourly_cap', sender: { id: '33333333-3333-4333-8333-333333333333', name: long }, limit: 10000, count: 20 })])}
    timezone="UTC" canManage workspaceSlug="acme" />);
  const rows = within(screen.getByRole('region', { name: dropsHeading })).getAllByRole('listitem');
  expect(within(rows[0]).getByText('Former teammate')).toHaveClass('kb-drops-former');
  expect(rows[0]).toHaveTextContent('Former teammate: 2,048 messages, over 20 an hour from one sender');
  expect(rows[1]).toHaveTextContent(`${long}: 20 messages, the workspace was over 10,000 an hour`);
});

test('more than five rows show the five newest, then Show all and Show fewer', () => {
  const twenty = Array.from({ length: 20 }, (_, index) => drop({ count: index + 1, last_at: new Date(Date.UTC(2026, 11, 10, 20 - index)).toISOString() }));
  render(<EmailChannelSection settings={withKB(twenty)} timezone="UTC" canManage workspaceSlug="acme" />);
  const block = screen.getByRole('region', { name: dropsHeading });
  const list = within(block).getByRole('list');
  expect(within(list).getAllByRole('listitem')).toHaveLength(5);
  expect(within(list).getAllByRole('listitem')[0]).toHaveTextContent('1 message,');
  const more = within(block).getByRole('button', { name: 'Show all 20' });
  expect(more).toHaveAttribute('aria-expanded', 'false');
  expect(more).toHaveAttribute('aria-controls', list.id);
  fireEvent.click(more);
  expect(within(list).getAllByRole('listitem')).toHaveLength(20);
  const fewer = within(block).getByRole('button', { name: 'Show fewer' });
  expect(fewer).toHaveAttribute('aria-expanded', 'true');
  fireEvent.click(fewer);
  expect(within(list).getAllByRole('listitem')).toHaveLength(5);
});

test('shows no knowledge base address when the server offers none', () => {
  render(<EmailChannelSection settings={{ ...hosted, kb_address: null }} timezone="UTC" canManage workspaceSlug="acme" />);
  expect(screen.queryByText(/draft article/i)).not.toBeInTheDocument();
});

test('offers no forwarding address when the server does not host mail', () => {
  render(<EmailChannelSection settings={{ ...connected, hosted_address: null }} timezone="UTC" canManage />);
  expect(screen.queryByRole('textbox', { name: /forwarding address/i })).not.toBeInTheDocument();
  expect(screen.getByRole('textbox', { name: /inbound url/i })).toBeInTheDocument();
});

test('an admin renames the workspace address and warns that the old one stops working', () => {
  const onSaveSlug = vi.fn();
  render(<EmailChannelSection settings={hosted} timezone="UTC" canManage workspaceSlug="acme" onSaveSlug={onSaveSlug} />);
  expect(screen.getByText(/old address stops receiving mail/i)).toBeInTheDocument();
  expect(screen.getByText(/old help center links stop working/i)).toBeInTheDocument();
  fireEvent.change(screen.getByRole('textbox', { name: /workspace address name/i }), { target: { value: 'acme-support' } });
  fireEvent.click(screen.getByRole('button', { name: /save address name/i }));
  expect(onSaveSlug).toHaveBeenCalledWith('acme-support');
});

test('an agent sees the forwarding address but cannot rename it', () => {
  render(<EmailChannelSection settings={hosted} timezone="UTC" canManage={false} workspaceSlug="acme" />);
  expect(screen.getByRole('textbox', { name: /forwarding address/i })).toHaveValue('support@acme.colliedesk.com');
  expect(screen.queryByRole('textbox', { name: /workspace address name/i })).not.toBeInTheDocument();
});

test('the support address save shows Saving…, refuses a second submit, then Saved until edited', () => {
  const onSave = vi.fn();
  const { rerender } = render(<EmailChannelSection settings={connected} timezone="UTC" canManage onSave={onSave} addressSave={{ pending: true }} />);
  expect(screen.getByRole('button', { name: 'Saving…' })).toBeDisabled();
  fireEvent.submit(screen.getByRole('textbox', { name: /support address/i }));
  expect(onSave).not.toHaveBeenCalled();
  rerender(<EmailChannelSection settings={connected} timezone="UTC" canManage onSave={onSave} addressSave={{ saved: true }} />);
  expect(screen.getByRole('button', { name: /save support address/i })).toBeEnabled();
  expect(screen.getByText('Saved')).toHaveAttribute('role', 'status');
  fireEvent.change(screen.getByRole('textbox', { name: /support address/i }), { target: { value: 'help@example.com' } });
  expect(screen.queryByText('Saved')).not.toBeInTheDocument();
});

test('a failed support address save shows its message next to the form', () => {
  render(<EmailChannelSection settings={connected} timezone="UTC" canManage addressSave={{ error: 'Address refused.' }} />);
  expect(screen.getByRole('alert')).toHaveTextContent('Address refused.');
});

test('the address name save shows Saving… and Saved separately from the support address', () => {
  const onSaveSlug = vi.fn();
  const { rerender } = render(<EmailChannelSection settings={hosted} timezone="UTC" canManage workspaceSlug="acme" onSaveSlug={onSaveSlug} slugSave={{ pending: true }} />);
  expect(screen.getByRole('button', { name: 'Saving…' })).toBeDisabled();
  expect(screen.getByRole('button', { name: /save support address/i })).toBeEnabled();
  fireEvent.submit(screen.getByRole('textbox', { name: /workspace address name/i }));
  expect(onSaveSlug).not.toHaveBeenCalled();
  rerender(<EmailChannelSection settings={hosted} timezone="UTC" canManage workspaceSlug="acme" onSaveSlug={onSaveSlug} slugSave={{ saved: true }} />);
  expect(screen.getByRole('status')).toHaveTextContent('Saved');
});

test('the inbound URL has its own copy button', async () => {
  const writeText = vi.fn().mockResolvedValue(undefined);
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
  render(<EmailChannelSection settings={disconnected} timezone="UTC" canManage />);
  fireEvent.click(screen.getByRole('button', { name: 'Copy inbound URL' }));
  expect(writeText).toHaveBeenCalledWith(disconnected.inbound_url);
  expect(await screen.findByText(/copied/i)).toBeInTheDocument();
});

test('outgoing email that is not configured reads as a warning, not a footnote', () => {
  render(<EmailChannelSection settings={disconnected} timezone="UTC" canManage />);
  expect(screen.getByRole('note')).toHaveTextContent(/outgoing email is not configured/i);
});

const provider: EmailChannelSettings = {
  ...connected,
  domain_verification: 'provider',
  channel: {
    ...connected.channel!,
    dns_records: [
      { record: 'DKIM', type: 'TXT', name: 'resend._domainkey', value: 'p=MIGfMA0GCSqGSIb3DQEBAQUAA4GN', priority: null, status: 'verified' },
      { record: 'SPF', type: 'MX', name: 'send', value: 'feedback-smtp.us-east-1.amazonses.com', priority: 10, status: 'pending' },
    ],
  },
};

test('asks for the TXT proof first and lists the provider DNS records with their status', () => {
  const onVerifyDomain = vi.fn();
  render(<EmailChannelSection settings={provider} timezone="UTC" canManage onVerifyDomain={onVerifyDomain} />);
  expect(screen.getByRole('textbox', { name: /txt record name/i })).toHaveValue('_colliedesk.example.com');
  expect(screen.getByRole('textbox', { name: /txt record value/i })).toHaveValue('colliedesk-verification=abc123');
  const table = screen.getByRole('table', { name: /dns records to publish/i });
  const rows = within(table).getAllByRole('row');
  expect(rows).toHaveLength(3);
  expect(within(rows[1]).getByText('resend._domainkey')).toBeInTheDocument();
  expect(within(rows[1]).getByText('p=MIGfMA0GCSqGSIb3DQEBAQUAA4GN')).toBeInTheDocument();
  expect(within(rows[1]).getByText('Verified')).toBeInTheDocument();
  expect(within(rows[2]).getByText('MX')).toBeInTheDocument();
  expect(within(rows[2]).getByText('10')).toBeInTheDocument();
  expect(within(rows[2]).getByText('Pending')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: /verify domain/i }));
  expect(onVerifyDomain).toHaveBeenCalled();
});

test('disables Verify domain while a check is running', () => {
  render(<EmailChannelSection settings={provider} timezone="UTC" canManage verifyPending />);
  expect(screen.getByRole('button', { name: /checking/i })).toBeDisabled();
});

test('says the records are not available yet when the provider has not created the domain', () => {
  render(<EmailChannelSection settings={{ ...provider, channel: { ...provider.channel!, dns_records: [] } }} timezone="UTC" canManage />);
  expect(screen.queryByRole('table')).not.toBeInTheDocument();
  expect(screen.getByText(/select verify domain to get the dns records/i)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: /verify domain/i })).toBeInTheDocument();
});

test('shows why the last verification did not succeed', () => {
  render(<EmailChannelSection settings={provider} timezone="UTC" canManage verifyError="Publish the DNS records listed in the email settings." />);
  expect(screen.getByRole('alert')).toHaveTextContent('Publish the DNS records listed in the email settings.');
});

test('shows that sending is paused after spam complaints, why, and that only support can lift it', () => {
  const paused: EmailChannelSettings = { ...connected, sending_pause: { paused_at: '2026-10-18T08:30:00Z', reason: '3 spam complaints on 100 replies sent in the last 7 days (3.00%).' } };
  render(<EmailChannelSection settings={paused} timezone="UTC" canManage />);
  const note = screen.getByRole('alert', { name: /email sending is paused/i });
  expect(note).toHaveTextContent('3 spam complaints on 100 replies sent in the last 7 days (3.00%).');
  expect(note).toHaveTextContent(/replies you write stay queued/i);
  expect(note).toHaveTextContent(/contact support/i);
});

test('shows no pause notice for a workspace that is sending', () => {
  render(<EmailChannelSection settings={connected} timezone="UTC" canManage />);
  expect(screen.queryByText(/email sending is paused/i)).not.toBeInTheDocument();
});

test('says the records expired and to verify again', () => {
  const expired = { ...provider, channel: { ...provider.channel!, dns_records: [], dns_records_expired_at: '2026-10-18T08:30:00Z' } };
  render(<EmailChannelSection settings={expired} timezone="UTC" canManage />);
  expect(screen.getByText(/expired because the domain was not verified within 7 days/i)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: /verify domain/i })).toBeInTheDocument();
});

test('while Gmail sends, domain verification is folded away and says it is not needed', () => {
  const gmailConnection = { provider: 'google' as const, address: 'support@example.com', status: 'connected' as const, error_code: null, error: null, failed_at: null, connected_at: '2026-10-19T08:00:00Z' };
  render(<EmailChannelSection settings={{ ...connected, gmail: { ...connected.gmail, connection: gmailConnection } }} timezone="UTC" canManage />);
  const summary = screen.getByText(/not needed while replies go through your mailbox/);
  const details = summary.closest('details');
  expect(details).not.toBeNull();
  expect(details).not.toHaveAttribute('open');
  expect(details).toContainElement(screen.getByRole('textbox', { name: /txt record name/i }));
});

test('Escape closes the disconnect email question like Cancel', () => {
  const onDisconnect = vi.fn();
  render(<EmailChannelSection settings={connected} timezone="UTC" canManage onDisconnect={onDisconnect} />);
  fireEvent.click(screen.getByRole('button', { name: /disconnect email/i }));
  fireEvent.keyDown(screen.getByRole('group', { name: 'Disconnect email?' }), { key: 'Escape' });
  expect(screen.queryByRole('group', { name: 'Disconnect email?' })).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: /disconnect email/i })).toHaveFocus();
  expect(onDisconnect).not.toHaveBeenCalled();
});

test('Gmail is offered once the channel is connected, and connecting it calls back', async () => {
  const onConnectGmail = vi.fn();
  const { rerender } = render(<EmailChannelSection settings={disconnected} timezone="UTC" canManage onConnectMailbox={onConnectGmail} />);
  expect(screen.queryByRole('button', { name: 'Connect Gmail' })).not.toBeInTheDocument();
  rerender(<EmailChannelSection settings={connected} timezone="UTC" canManage onConnectMailbox={onConnectGmail} />);
  fireEvent.click(await screen.findByRole('button', { name: 'Connect Gmail' }));
  expect(onConnectGmail).toHaveBeenCalled();
});

test('with Gmail sending, a server without SMTP is not a warning, and a broken Gmail is not "configure SMTP"', async () => {
  const gmailConnection = { provider: 'google' as const, address: 'support@example.com', status: 'connected' as const, error_code: null, error: null, failed_at: null, connected_at: '2026-10-19T08:00:00Z' };
  const viaGmail: EmailChannelSettings = { ...connected, smtp: disconnected.smtp, sending_from: 'support@example.com', gmail: { ...connected.gmail, connection: gmailConnection } };
  const { rerender } = render(<EmailChannelSection settings={viaGmail} timezone="UTC" canManage />);
  expect(screen.queryByText(/outgoing email is not configured/i)).not.toBeInTheDocument();
  expect(await screen.findByText(/Replies are sent through Gmail from support@example.com/)).toBeInTheDocument();
  const broken: EmailChannelSettings = {
    ...viaGmail, sending_from: null,
    gmail: { ...viaGmail.gmail, connection: { ...gmailConnection, status: 'failed', error_code: 'revoked', error: 'Reconnect Gmail.', failed_at: '2026-10-19T09:00:00Z' } },
  };
  rerender(<EmailChannelSection settings={broken} timezone="UTC" canManage />);
  expect(screen.queryByText(/configure SMTP on the server/i)).not.toBeInTheDocument();
  expect(screen.getByRole('alert')).toHaveTextContent('Gmail stopped sending');
});

test('a browser without the clipboard (a server on plain http) says the copy failed instead of doing nothing', async () => {
  Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true });
  render(<EmailChannelSection settings={hosted} timezone="UTC" canManage workspaceSlug="acme" />);
  fireEvent.click(screen.getByRole('button', { name: /copy forwarding address/i }));
  expect(await screen.findByText('Could not copy. Select the text and copy it yourself.')).toHaveAttribute('role', 'status');
  cleanup();
  render(<EmailChannelSection settings={disconnected} timezone="UTC" canManage />);
  fireEvent.click(screen.getByRole('button', { name: 'Copy inbound URL' }));
  expect(await screen.findByText('Could not copy. Select the text and copy it yourself.')).toBeInTheDocument();
});

test('a verified domain says every mailbox on it shares the verification', () => {
  render(<EmailChannelSection part="replies" settings={{ ...connected, channel: { ...connected.channel!, domain_verified_at: '2026-10-15T00:00:00Z' } }} timezone="UTC" canManage />);
  expect(screen.getByText(/The verification is for example\.com: every mailbox on it shares it\./)).toBeInTheDocument();
});

test('on a server without hosted mail, the inbound URL says what it is for, links the guide and gives a test request with the new secret', () => {
  render(<EmailChannelSection settings={connected} timezone="UTC" canManage createdSecret="s3cret-value" part="connection" />);
  expect(screen.getByText('Have a forwarder send your mail to the inbound URL.')).toBeInTheDocument();
  const why = screen.getByRole('button', { name: 'About Inbound URL' });
  expect(why).toHaveAccessibleDescription(/Your mailbox cannot send to the inbound URL by itself/i);
  expect(why).toHaveAccessibleDescription(/not your email password/i);
  fireEvent.click(why);
  expect(screen.getByRole('link', { name: /how mail reaches the inbound url/i }))
    .toHaveAttribute('href', 'https://colliedesk.com/docs/self-host/email#3-forward-mail-to-colliedesk');
  const example = (screen.getByRole('textbox', { name: /test request/i }) as HTMLTextAreaElement).value;
  expect(example).toContain(`curl -sS -X POST '${connected.inbound_url}'`);
  expect(example).toContain("'X-Colliedesk-Inbound-Secret: s3cret-value'");
  expect(example).toContain('To: support@example.com');
  expect(screen.getByRole('button', { name: /copy test request/i })).toBeInTheDocument();
});

test('before a secret is shown, the test request names where the secret goes', () => {
  render(<EmailChannelSection settings={connected} timezone="UTC" canManage part="connection" />);
  expect((screen.getByRole('textbox', { name: /test request/i }) as HTMLTextAreaElement).value).toContain('X-Colliedesk-Inbound-Secret: YOUR_INBOUND_SECRET');
});

test('a workspace with a hosted forwarding address gets no inbound URL guide', () => {
  render(<EmailChannelSection settings={{ ...connected, hosted_address: 'support@acme.colliedesk.com' }} timezone="UTC" canManage part="connection" />);
  expect(screen.queryByRole('textbox', { name: /test request/i })).toBeNull();
});

test('replies say in plain words that this server sends them; the SMTP details are under Server details for admins only', () => {
  const view = render(<EmailChannelSection settings={connected} timezone="UTC" canManage />);
  expect(screen.getByText('Replies are sent by this server\'s outgoing email.')).toBeInTheDocument();
  const details = screen.getByText(/smtp\.example\.net/).closest('details')!;
  expect(within(details).getByText('Server details')).toBeInTheDocument();
  expect(details).not.toHaveAttribute('open');
  expect(details).toHaveTextContent('smtp.example.net:587 · STARTTLS on · authenticated');
  view.unmount();
  render(<EmailChannelSection settings={connected} timezone="UTC" canManage={false} />);
  expect(screen.getByText('Replies are sent by this server\'s outgoing email.')).toBeInTheDocument();
  expect(screen.queryByText('Server details')).not.toBeInTheDocument();
  expect(screen.queryByText(/smtp\.example\.net/)).not.toBeInTheDocument();
});

test('the new inbound secret, shown once, has its own Copy button with the copied feedback', async () => {
  const writeText = vi.fn().mockResolvedValue(undefined);
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
  render(<EmailChannelSection settings={connected} timezone="UTC" canManage createdSecret="key.secret" part="connection" />);
  fireEvent.click(screen.getByRole('button', { name: 'Copy inbound secret' }));
  expect(writeText).toHaveBeenCalledWith('key.secret');
  expect(await screen.findByText('Secret copied')).toHaveAttribute('role', 'status');
  expect(screen.getByRole('textbox', { name: /inbound secret/i })).toHaveAccessibleDescription('Copy this secret now. It is not shown again; rotating it stops the old one.');
});

test('the new secret opens below the button that made it, so the button stays under the pointer, and takes the focus', () => {
  const creating = { ...connected, channel: { ...connected.channel!, secret_set: false, secret_rotated_at: null } };
  const { rerender } = render(<EmailChannelSection settings={creating} timezone="UTC" canManage part="connection" />);
  const button = screen.getByRole('button', { name: 'Create inbound secret' });
  rerender(<EmailChannelSection settings={connected} timezone="UTC" canManage createdSecret="key.secret" part="connection" />);
  const field = screen.getByRole('textbox', { name: /inbound secret/i });
  expect(field).toHaveFocus();
  expect(button.compareDocumentPosition(field) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
});

test('while the secret is being made the button says so and takes no second press', () => {
  const creating = { ...connected, channel: { ...connected.channel!, secret_set: false, secret_rotated_at: null } };
  const onRotate = vi.fn();
  const { rerender } = render(<EmailChannelSection settings={creating} timezone="UTC" canManage rotatePending="create" onRotate={onRotate} part="connection" />);
  const button = screen.getByRole('button', { name: 'Creating inbound secret…' });
  expect(button).toBeDisabled();
  fireEvent.click(button);
  expect(onRotate).not.toHaveBeenCalled();
  rerender(<EmailChannelSection settings={connected} timezone="UTC" canManage rotatePending="rotate" onRotate={onRotate} part="connection" />);
  expect(screen.getByRole('button', { name: 'Rotating inbound secret…' })).toBeDisabled();
});
