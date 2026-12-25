import { useState } from 'react';
import type { Invite } from '../../api/schemas';
import { formatDate, stampTitle } from '../../lib/format-date';
import { messages } from '../../messages';
import { InviteLink } from './invite-link';
import { invitesMessages as m } from './invites-messages';
import { RowMenu } from './row-menu';
import type { RowMenuItem } from './row-menu';
import { useEndedAnnouncement } from './use-ended-announcement';
import { emailedLine, inviteRefusal } from './use-invites';
import type { InvitesSectionData, RowState } from './use-invites';

// When the word of each state was true; sending and not sent have no time of their own.
const stamp: Record<Invite['state'], (invite: Invite) => string | null> = {
  sending: () => null, not_sent: () => null, sent: (invite) => invite.sent_at, opened: (invite) => invite.opened_at,
  link_made: (invite) => invite.created_at, joined: (invite) => invite.used_at, expired: (invite) => invite.expires_at, revoked: (invite) => invite.revoked_at,
};
const live: ReadonlySet<Invite['state']> = new Set(['sending', 'sent', 'opened', 'link_made', 'not_sent']);

export const pendingInvite = (invite: Invite) => live.has(invite.state);

function When({ at, timezone }: { at: string; timezone: string }) {
  return <time dateTime={at} title={stampTitle(at, timezone)}>{formatDate(at, timezone)}</time>;
}

interface InviteListProps {
  data: InvitesSectionData;
  timezone: string;
  canCreate: boolean;
  canRevoke: boolean;
  mayGive: (invite: Invite) => boolean;
}

// InviteList says who was invited, with which roles, what is known and until when. A row's ⋯ holds what may be done with it;
// what it did shows under that one row.
export function InviteList({ data, timezone, canCreate, canRevoke, mayGive }: InviteListProps) {
  const { invites, actions, canEmail } = data;
  const [more, setMore] = useState<RowState & { id: string }>();
  const revoked = useEndedAnnouncement(invites, (invite) => invite.id, (invite) => invite.state === 'revoked', (invite) => m.revoked(invite.email));

  const run = async (invite: Invite, delivery: 'email' | 'link') => {
    if (more?.id === invite.id && more.busy) return;
    setMore({ id: invite.id, busy: true });
    try {
      const made = await actions.resend.mutateAsync({ id: invite.id, delivery });
      if (delivery === 'link') setMore(made.url ? { id: invite.id, url: made.url, note: m.earlierWork, fresh: true } : { id: invite.id, error: m.makeNewOne });
      else setMore({ id: invite.id, emailed: { id: invite.id, again: Boolean(invite.sent_at), until: made.invite.expires_at } });
    } catch (error) {
      setMore({ id: invite.id, error: inviteRefusal(error, messages.settingsActionFailed) });
    }
  };
  const actionsOf = (invite: Invite): RowMenuItem[] => {
    if (invite.state === 'joined' || invite.state === 'revoked') return [];
    const items: RowMenuItem[] = [];
    if (canCreate && mayGive(invite)) {
      // An email that never went yet cannot be sent again: it is still waiting.
      if (canEmail && !(invite.state === 'sending' && !invite.sent_at)) {
        const byEmail = invite.state === 'link_made' || (invite.state === 'expired' && !invite.sent_at);
        items.push({ key: 'resend', label: byEmail ? m.sendByEmail : m.resend, onSelect: () => void run(invite, 'email') });
      }
      items.push({ key: 'new-link', label: m.copyNewLink, onSelect: () => void run(invite, 'link') });
    }
    if (canRevoke && pendingInvite(invite)) items.push({ key: 'revoke', label: m.revoke, danger: true, onSelect: () => { setMore(undefined); actions.revoke.mutate(invite.id); } });
    return items;
  };

  return <>
    <p role="status" className="sr-only">{revoked}</p>
    {invites.length > 0 && <ul className="inv-list" aria-label={m.list}>{invites.map((invite) => {
      const at = stamp[invite.state](invite);
      const menu = actionsOf(invite);
      const failed = invite.state === 'not_sent';
      const reason = failed ? m.sendErrors[invite.send_error ?? 'refused'] : undefined;
      return <li key={invite.id} data-ended={invite.state === 'expired' || invite.state === 'revoked' || invite.state === 'joined' ? '' : undefined}>
        <div><strong>{invite.email}</strong><small>{invite.roles.map((role) => role.name).join(', ')}</small></div>
        <div>
          <span className="inv-state" data-state={invite.state}>{m.state[invite.state]}{at && <>{' '}<When at={at} timezone={timezone} /></>}</span>
          {reason ? <small data-quiet="state">{reason}</small>
            : pendingInvite(invite) && <small>{m.linkWorksUntil} <When at={invite.expires_at} timezone={timezone} /></small>}
        </div>
        {menu.length > 0 && <RowMenu label={invite.email} items={menu} />}
        {more?.id === invite.id && !more.busy && <div className="inv-more">
          {more.emailed && <p role="status">{emailedLine(invites, more.emailed, formatDate(more.emailed.until, timezone))}</p>}
          {more.url && <InviteLink url={more.url} email={invite.email} note={more.note} fresh={more.fresh} onFresh={() => setMore((current) => current && { ...current, fresh: false })} />}
          {more.error && <p role="alert" className="error-copy">{more.error}</p>}
        </div>}
      </li>;
    })}</ul>}
  </>;
}
