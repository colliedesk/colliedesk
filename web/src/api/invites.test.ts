import { expect, test } from 'vitest';
import { inviteListSchema } from './invites';
import { agentSchema, invitePreviewSchema, teamMemberSchema } from './schemas';

// The server is what checks an address. An answer that refuses one it kept would take the whole page with it.
const odd = ['jack@localhost', 'bob@acme', 'josé@x.example', 'ann&co@x.example'];

test('an address the server took never breaks the invite list', () => {
  const items = odd.map((email) => ({ id: '11111111-1111-4111-8111-111111111111', email, roles: [], created_by_email: email, created_at: '2026-12-25T10:00:00Z',
    expires_at: '2027-01-01T10:00:00Z', used_at: null, revoked_at: null, state: 'sent', sent_at: null, opened_at: null, send_error: null }));
  expect(inviteListSchema.parse({ items, can_email: true, seats_left: null }).items.map((invite) => invite.email)).toEqual(odd);
});

test('nor the person who joined with it, nor their invite page', () => {
  for (const email of odd) {
    for (const schema of [agentSchema, teamMemberSchema, invitePreviewSchema]) expect(schema.shape.email.safeParse(email).success).toBe(true);
  }
});
