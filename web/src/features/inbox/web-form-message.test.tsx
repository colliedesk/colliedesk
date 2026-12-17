import { render, screen } from '@testing-library/react';
import { beforeAll, expect, test } from 'vitest';
import { messageSchema, type Message } from '../../api/schemas';
import { TimelinePanel } from './timeline-panel';
import { presenceViewPart } from './presence-part';

const typed: Message = {
  id: '77777777-7777-4777-8777-777777777777', conversation_id: '11111111-1111-4111-8111-111111111111', author_agent_id: null, author_name: null, agent_token: null, ai_draft_id: null, ai_draft_outcome: null, ai_draft_source: null, drafted_by: null, agent_request_id: null,
  kind: 'incoming', body: 'Keep me posted.', body_html: null, origin: null, attachments: [], cc: [], created_at: '2026-10-14T00:00:00Z', delivery: null, reply_number: null,
  email: { from: 'reader@example.com', authentication: 'none', via: 'web_form', attachments: [], original_attachment_id: null },
};


// The presence chunk loads when somebody else is on a conversation, a reply is refused or a notice shows;
// start with it there, so no test ends while it is still on its way (vitest refuses a module asked for
// after the test environment is gone).
beforeAll(async () => {
  presenceViewPart.preload();
  await import('./presence-view');
});

test('labels a web form message as an unverified sender', () => {
  render(<TimelinePanel items={[typed]} timezone="UTC" />);
  expect(screen.getByText('reader@example.com')).toBeInTheDocument();
  expect(screen.getByText('Unverified sender (web form)')).toBeInTheDocument();
  expect(screen.queryByText('Sender not verified')).not.toBeInTheDocument();
});

test('a message a reader left on a help center article loads and is labelled as an unverified sender', () => {
  const left = messageSchema.parse({ ...typed, email: { ...typed.email, via: 'help_center' } });
  render(<TimelinePanel items={[left]} timezone="UTC" />);
  expect(screen.getByText('reader@example.com')).toBeInTheDocument();
  expect(screen.getByText('Unverified sender (help center)')).toBeInTheDocument();
  expect(screen.queryByText('Sender not verified')).not.toBeInTheDocument();
});

test('a sender that could not be verified explains what it means and what to do', () => {
  const mail: Message = { ...typed, email: { from: 'reader@example.com', authentication: 'none', via: 'platform', attachments: [], original_attachment_id: null } };
  render(<TimelinePanel items={[mail]} timezone="UTC" />);
  const badge = screen.getByText('Sender not verified');
  const help = 'The email carried no proof of who sent it, so the address may be forged. Check the request before you share account details or follow a link in it.';
  expect(badge).toHaveAttribute('title', help);
  expect(badge).toHaveTextContent(help);
});

test('a help center request the visitor confirmed from its email is marked as a proven address, with when the form was sent in the agent\'s timezone', async () => {
  const confirmed = messageSchema.parse({ ...typed, created_at: '2026-12-17T09:00:00Z',
    email: { ...typed.email, via: 'help_center', authentication: 'pass', submitted_at: '2026-12-16T22:30:00Z' } });
  render(<TimelinePanel items={[confirmed]} timezone="Asia/Ho_Chi_Minh" />);
  const help = 'The sender opened a link sent to this address, so the address is theirs.';
  const badge = await screen.findByText('Email confirmed (help center)');
  expect(badge).toHaveAttribute('title', help);
  expect(badge).toHaveClass('badge', 'badge-confirmed');
  expect(badge).toHaveTextContent(help);
  expect(screen.getByText(/^Sent/)).toHaveTextContent(/Sent Dec 17, 5:30\s?AM/);
  expect(screen.getByText(/^Sent/).querySelector('time')).toHaveAttribute('dateTime', '2026-12-16T22:30:00Z');
  expect(screen.queryByText('Unverified sender (help center)')).not.toBeInTheDocument();
  expect(screen.queryByText('Sender not verified')).not.toBeInTheDocument();
});
