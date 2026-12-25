import { useId } from 'react';
import type { Invite } from '../../api/schemas';
import { messages } from '../../messages';
import { HelpTip } from '../../ui/help-tip';
import { InviteForm, inviteBatchSize } from './invite-form';
import { InviteList } from './invite-list';
import { InviteResult } from './invite-result';
import { invitesMessages as m } from './invites-messages';
import type { TypedAddress } from './parse-emails';
import { useInviteDraft } from './use-invite-draft';
import type { InviteDraft } from './use-invite-draft';
import { inviteRefusal, mayGive } from './use-invites';
import type { InvitesSectionData } from './use-invites';
import type { InviteDelivery } from '../../api/invites';
import './role-pickers.css';
import './invites.css';

interface InvitesSectionProps extends InvitesSectionData {
  timezone: string;
  canCreateInvites: boolean;
  // canRevokeInvites: Revoke on a pending invite needs team:revoke.
  canRevokeInvites?: boolean;
  // canManageRoles: a sign-in link for a member needs team:manage_roles.
  canManageRoles?: boolean;
  // billingLink: the person reads billing on a server that sells plans, so "change the plan" may link there.
  billingLink?: boolean;
  // myPermissions is what the person holds: an invite whose roles hold more is refused by the server, so no new link is offered for it.
  myPermissions?: readonly string[];
  // draft keeps the typed addresses where the page can hold them; without one the form keeps its own.
  draft?: InviteDraft;
  // onPeople opens the People tab, where this page has one.
  onPeople?: () => void;
}

export function InvitesSection({ timezone, canCreateInvites, canRevokeInvites = false, canManageRoles = false, billingLink = false, myPermissions, draft, onPeople, ...data }: InvitesSectionProps) {
  const own = useInviteDraft();
  const { text, setText, picked, setPicked } = draft ?? own;
  const { invites, roles = [], canEmail, seatsLeft, loaded, loadFailed, onReload, actions, last, setLast } = data;
  const id = useId();
  // An invite gives the Agent role unless the person picks others.
  const agent = roles.find((role) => role.system === 'agent');
  const chosen = picked ?? (agent ? [agent.id] : []);
  const give = (invite: Invite) => mayGive(invite, roles, myPermissions);
  const noSeats = seatsLeft === 0 ? `${id}-no-seats` : undefined;

  const send = (delivery: InviteDelivery, entries: TypedAddress[]) => {
    const roleIds = chosen;
    const atPress = picked;
    const batch = entries.slice(0, inviteBatchSize);
    const overflow = entries.slice(inviteBatchSize);
    void actions.bulk.mutateAsync({ emails: batch.map((entry) => entry.input), role_ids: roleIds, delivery }).then((made) => {
      const again = new Set(['invalid_email', 'no_seat', 'email_limit']);
      const rest = [...made.items.filter((item) => again.has(item.outcome)).map((item) => item.input), ...overflow.map((entry) => entry.input)];
      setText(rest.join('\n'));
      // Roles picked while this press was out are for the next one.
      if (rest.length === 0) setPicked((now) => (now === atPress ? null : now));
      const unsaid = made.items.some((item) => item.outcome !== 'invited' || (made.delivery === 'link' && !item.url));
      setLast({ delivery: made.delivery, roleIds, items: made.items, rows: {}, focus: made.delivery === 'link' && made.items.some((item) => item.url) ? 'links' : unsaid ? 'head' : undefined });
    }, () => undefined);
  };
  const failure = actions.bulk.error ? inviteRefusal(actions.bulk.error, actions.bulk.variables?.delivery === 'link' ? m.unknownLinks : m.unknownSend) : undefined;

  return (
    <section className="settings-card" aria-labelledby="invites-heading"><div className="section-heading"><div className="heading-with-tip"><h2 id="invites-heading">{messages.invites}</h2><HelpTip label={messages.invites} text={m.why} /></div><p>{m.description}</p></div>
      <div className="settings-body settings-rows">
        {canCreateInvites
          ? <InviteForm text={text} onText={setText} roles={roles} chosen={chosen} onRoles={setPicked} canEmail={canEmail} seatsLeft={seatsLeft} noSeatsId={noSeats}
            canRevoke={canRevokeInvites} billingLink={billingLink} sending={actions.bulk.isPending ? actions.bulk.variables?.delivery : undefined} failure={failure} onSend={send} />
          : <p className="muted-copy" data-quiet="state">{m.cannotInvite}</p>}
        {canCreateInvites && <InviteResult data={data} timezone={timezone} canManageRoles={canManageRoles} mayGive={give} noSeats={noSeats} onPeople={onPeople}
          onInvited={(input) => setText((now) => now.split('\n').filter((line) => line.trim() !== input).join('\n'))} />}
        {loadFailed && <p role="alert" className="error-copy">{m.loadFailed}{' '}<button type="button" className="link-action" onClick={onReload}>{m.tryAgain}</button></p>}
        {/* A reread that fails keeps what was read: a link that shows only once lives in the list. */}
        {loaded && invites.length === 0
          ? <p className="empty-copy">{m.empty}</p>
          : (loaded || !loadFailed) && <InviteList data={data} timezone={timezone} canCreate={canCreateInvites} canRevoke={canRevokeInvites} mayGive={give} />}
      </div>
    </section>
  );
}
