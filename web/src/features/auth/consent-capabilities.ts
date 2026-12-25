import type { TokenPermission } from '../../api/schemas';

// What an AI app may do once allowed, in four lines a person reads before pressing Allow. The grant follows
// the person's roles (it reads their permissions on every call), so each line is held or not from the
// permissions they hold now. Ordered by reach: reading, writing only the team sees, emailing customers,
// changing the workspace.
export interface Capability {
  key: 'read' | 'draft' | 'send' | 'manage';
  title: string;
  detail: string;
  held: boolean;
  // sendsEmail marks the line that reaches outside the workspace.
  sendsEmail: boolean;
}

const lines: { key: Capability['key']; title: string; detail: string; needs: TokenPermission[]; sendsEmail?: boolean }[] = [
  { key: 'read', title: 'Read conversations and customers', detail: 'Inbox, messages, contacts, help center articles', needs: ['conversations:read'] },
  { key: 'draft', title: 'Write notes and reply drafts', detail: 'Only your team sees them until someone sends', needs: ['messages:note', 'ai_assist:create'] },
  { key: 'send', title: 'Reply to customers', detail: 'Replies go out from your support address', needs: ['messages:send'], sendsEmail: true },
  { key: 'manage', title: 'Manage the workspace', detail: 'Tags, saved replies, channels and settings', needs: ['workspace:update'] },
];

// consentCapabilities holds a line when the person holds any permission it names.
export function consentCapabilities(permissions: readonly string[]): Capability[] {
  const held = new Set(permissions);
  return lines.map(({ needs, sendsEmail = false, ...line }) => ({ ...line, held: needs.some((name) => held.has(name)), sendsEmail }));
}
