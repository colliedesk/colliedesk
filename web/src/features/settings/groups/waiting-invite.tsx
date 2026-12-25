import { useEffect, useId, useRef } from 'react';
import type { ReactNode } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { groupsKey } from '../../../api/groups';
import type { Group } from '../../../api/groups';
import type { InviteBatch, InviteBatchItem } from '../../../api/invites';
import { inviteBatchSize, NoSeats } from '../invite-form';
import { ListedLink } from '../invite-link';
import { invitesMessages as im } from '../invites-messages';
import { inviteRefusal, useInviteActions } from '../use-invites';
import { groupsMessages as m } from './messages';

// What inviting needs to know, for a person who may invite.
export interface Inviting {
  role: { id: string; name: string };
  canEmail: boolean;
  noSeats: boolean;
  canRevoke: boolean;
  billingLink: boolean;
}

const why = (outcome: InviteBatchItem['outcome'], delivery: InviteBatch['delivery']) => {
  if (outcome === 'already_invited' && delivery === 'link') return im.outcomes.already_invited_link;
  if (outcome === 'email_limit' || outcome === 'already_invited' || outcome === 'already_member') return im.outcomes[outcome];
  return outcome === 'invited' ? '' : m.why[outcome];
};

// mayAsk is who the one press invites: not yet invited, with an address, and still on the team in Freshdesk. Someone
// deactivated there is invited one by one, from the import page.
export const mayAsk = (person: NonNullable<Group['waiting']>[number]) => !person.invited && !person.inactive_at_source && person.email.includes('@');

// The people Freshdesk had in a group who have no account yet, with the button that invites them as agents. They join
// the group when they accept, so nothing here touches the group itself.
export function WaitingInvite({ group, inviting, importPage }: { group: Group; inviting?: Inviting; importPage?: ReactNode }) {
  const id = useId();
  const client = useQueryClient();
  const box = useRef<HTMLDivElement>(null);
  const { one } = useInviteActions();
  const made = one.data;
  // The first link, else the line that says what happened: the button they replace is gone.
  useEffect(() => {
    if (made) (box.current?.querySelector<HTMLElement>('.inv-link input') ?? box.current?.querySelector<HTMLElement>('[role="status"]'))?.focus();
  }, [made]);

  const waiting = group.waiting ?? [];
  // One press invites as many as the invite form does; the rest get the button again on the next visit.
  const asked = waiting.filter(mayAsk).slice(0, inviteBatchSize);
  // The deactivated people left once nobody else can be asked: named, so the line is not read as about those just invited.
  const gone = asked.length === 0 ? waiting.filter((person) => !person.invited && person.inactive_at_source) : [];
  const nameOf = (item: InviteBatchItem) => waiting.find((person) => person.email === item.input)?.name ?? item.input;
  const off = one.isPending || inviting?.noSeats;
  const invite = () => {
    if (off || !inviting) return;
    void one.mutateAsync({ emails: asked.map((person) => person.email), role_ids: [inviting.role.id], delivery: inviting.canEmail ? 'email' : 'link' })
      .then(() => client.invalidateQueries({ queryKey: groupsKey }), () => undefined);
  };

  const invited = made?.items.filter((item) => item.outcome === 'invited') ?? [];
  const links = made?.delivery === 'link' ? invited.filter((item) => item.url) : [];
  const others = made?.items.filter((item) => item.outcome !== 'invited') ?? [];
  const said = !made ? ''
    : others.length ? [m.someInvited(invited.length, made.items.length), ...others.map((item) => `${nameOf(item)}: ${why(item.outcome, made.delivery)}`)].join(' ')
      : made.delivery === 'email' ? m.sent(invited.length) : links.length ? '' : im.linksShownOnce;
  const label = !inviting ? '' : one.isPending ? (inviting.canEmail ? im.sending : im.makingLinks)
    : (inviting.canEmail ? m.invite : m.makeLinks)(asked.length === 1 ? asked[0].name : asked.length, inviting.role.name);
  const offered = !made && inviting && asked.length > 0;

  return <div className="grp-invite" ref={box}>
    <div className="grp-waiting">
      <p>{m.waiting(m.listed(waiting.map((person) => (person.invited ? m.invitedName(person.name) : person.inactive_at_source ? m.goneName(person.name) : person.name))))}</p>
      {offered && <button type="button" aria-disabled={off || undefined} aria-describedby={inviting.noSeats ? id : undefined} onClick={invite}>{label}</button>}
      {said && <p role="status" tabIndex={-1}>{said}</p>}
    </div>
    {gone.length > 0 && importPage && <p>{m.goneInvite(gone.map((person) => person.name))} {importPage}.</p>}
    {offered && inviting.noSeats && <p className="warning-note" id={id}><NoSeats billingLink={inviting.billingLink} canRevoke={inviting.canRevoke} /></p>}
    {one.error && <p role="alert" className="error-copy">{inviteRefusal(one.error, one.variables?.delivery === 'link' ? im.unknownLinks : im.unknownSend)}</p>}
    {links.length > 0 && <>
      <ul className="grp-links">{links.map((item) => <li key={item.input}><span>{nameOf(item)}</span><ListedLink url={item.url!} email={item.email ?? item.input} /></li>)}</ul>
      <p>{m.copyNow}</p>
    </>}
  </div>;
}
