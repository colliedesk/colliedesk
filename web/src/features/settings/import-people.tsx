import { useCallback, useEffect, useId, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type { ImportPerson } from '../../api/imports';
import type { InviteBatchItem, InviteDelivery } from '../../api/invites';
import type { Invite, TeamMember } from '../../api/schemas';
import { messages } from '../../messages';
import { HelpTip } from '../../ui/help-tip';
import { CopyButton } from './copy-button';
import { importMessages as m } from './import-messages';
import { inviteBatchSize } from './invite-form';
import { InviteLink, ListedLink } from './invite-link';
import { pendingInvite } from './invite-list';
import { invitesMessages as im } from './invites-messages';
import { inviteRefusal, mayGive, revokedInvite } from './use-invites';
import type { InvitesSectionData, RowState } from './use-invites';
import './invites.css';

export interface ImportPeopleProps {
  people: ImportPerson[];
  // agents is the team, undefined until read; only active agents can be linked.
  agents?: TeamMember[];
  agentsFailed?: boolean;
  onRetryAgents?: () => void;
  // data is what an invite takes (use-invites.ts): the list, whether the server sends mail, and every press.
  data: InvitesSectionData;
  // imported is true once the import wrote replies a link moves; before that a link has nothing to move.
  imported: boolean;
  timezone: string;
  failed?: boolean;
  busy?: boolean;
  canInvite?: boolean;
  canRevoke?: boolean;
  billingLink?: boolean;
  myPermissions?: readonly string[];
  onRetry: () => void;
  onLink: (externalId: string, agentId: string) => void;
  onUnlink: (externalId: string) => void;
}

const agentName = (agent: TeamMember) => agent.display_name || agent.email;

// A press on the whole team, by email or by link; its rows say what happened to each.
interface Batch { delivery: InviteDelivery; items: InviteBatchItem[] }

function outcomeText(item: InviteBatchItem, byLink: boolean): ReactNode {
  switch (item.outcome) {
    case 'invalid_email': return im.importInvalid;
    case 'no_seat': return im.importNoSeat;
    case 'already_invited': return byLink ? im.outcomes.already_invited_link : im.outcomes.already_invited;
    case 'email_limit': return im.outcomes.email_limit;
    case 'already_member': return <>{im.outcomes.already_member}{' '}<a href="/settings/members">{im.openPeople}</a></>;
    case 'deactivated': return <>{im.outcomes.deactivated}{' '}<a href="/settings/members">{im.people_}</a>{' '}{im.outcomes.deactivatedEnd}</>;
    default: return undefined;
  }
}

// The line about the last press on everyone, following the list until nothing is on its way.
function headline(batch: Batch, invites: readonly Invite[]): string {
  const invited = batch.items.filter((item) => item.outcome === 'invited');
  const not = batch.items.length - invited.length;
  const rest = not > 0 ? im.seeList(not) : '';
  const say = (said: string) => [said, rest].filter(Boolean).join(' ');
  if (invited.length === 0) return rest;
  if (batch.delivery === 'link') {
    const made = invited.filter((item) => item.url);
    const left = made.filter((item) => !revokedInvite(invites, item.invite?.id)).length;
    return made.length === 0 ? say(im.linksShownOnce) : left > 0 ? say(im.linksMade(left)) : rest;
  }
  const states = invited.map((item) => invites.find((invite) => invite.id === item.invite?.id)?.state ?? item.invite?.state).filter((state) => state !== 'revoked');
  if (states.length === 0) return rest;
  const failed = states.filter((state) => state === 'not_sent').length;
  const sent = states.length - failed;
  const said = states.includes('sending') ? im.onTheirWay(states.length) : failed === 0 ? im.sent(sent) : sent > 0 ? im.sentSomeFailed(sent, failed) : im.noneSent(failed);
  return say(failed === 0 ? `${said} ${im.linkedWhenJoined}` : said);
}

// ImportPeople lists the agents of the Freshdesk account, so the team comes along with the tickets.
export function ImportPeople(props: ImportPeopleProps) {
  const { people, agents = [], agentsFailed, onRetryAgents, data, failed, canInvite = false, billingLink = false, onRetry } = props;
  // Who is not here yet is only known once both lists are read.
  const known = props.agents !== undefined && data.loaded;
  const { invites, canEmail, seatsLeft, actions } = data;
  const active = agents.filter((agent) => !agent.deactivated_at);
  const open = new Map(invites.filter(pendingInvite).map((invite) => [invite.email.toLowerCase(), invite]));
  const members = new Set(agents.map((agent) => agent.email.toLowerCase()));
  const linkedTo = (person: ImportPerson) => active.find((agent) => agent.id === person.linked_agent_id);
  // Everyone Invite all means: still works at Freshdesk, has an address, is not here and holds no invite.
  const todo = !known ? [] : people.filter((person) => person.active && person.email.includes('@') && !linkedTo(person) && !members.has(person.email.toLowerCase()) && !open.has(person.email.toLowerCase()));
  const [rows, setRows] = useState<Record<string, RowState>>({});
  const [batch, setBatch] = useState<Batch & { focus?: boolean }>();
  const [sending, setSending] = useState(false);
  const [failure, setFailure] = useState<string>();
  const said = useRef<HTMLParagraphElement>(null);
  const all = useRef<HTMLDivElement>(null);
  const setRow = useCallback((id: string, change: RowState) => setRows((now) => ({ ...now, [id]: { ...now[id], ...change } })), []);
  const noSeats = seatsLeft === 0;
  const delivery: InviteDelivery = canEmail ? 'email' : 'link';

  const inviteEveryone = async () => {
    if (noSeats || sending) return;
    setSending(true);
    setFailure(undefined);
    try {
      const made = await actions.bulk.mutateAsync({ emails: todo.slice(0, inviteBatchSize).map((person) => person.email), delivery });
      const byEmail = new Map(people.map((person) => [person.email.toLowerCase(), person.external_id]));
      setRows((now) => {
        const next = { ...now };
        for (const item of made.items) {
          const id = byEmail.get((item.email ?? item.input).toLowerCase());
          if (id) next[id] = item.url ? { url: item.url, listed: true } : { item: item.outcome === 'invited' ? undefined : item };
        }
        return next;
      });
      setBatch({ delivery: made.delivery, items: made.items, focus: true });
    } catch (error) {
      setFailure(inviteRefusal(error, delivery === 'link' ? im.unknownLinks : im.unknownSend));
    } finally {
      setSending(false);
    }
  };
  const head = batch ? headline(batch, invites) : '';
  const links = batch?.delivery === 'link' ? batch.items.filter((item) => item.url && !revokedInvite(invites, item.invite?.id)).map((item) => `${item.email ?? item.input}: ${item.url}`) : [];
  useEffect(() => {
    if (!batch?.focus) return;
    // Links: Copy all, or the one Copy of the one link; otherwise the line itself.
    if (batch.delivery === 'link' && links.length > 0) (all.current?.querySelector<HTMLElement>('button') ?? all.current?.closest('.settings-body')?.querySelector<HTMLElement>('.inv-link button'))?.focus();
    else said.current?.focus();
    setBatch((now) => now && { ...now, focus: false });
  }, [batch, links.length]);

  const count = Math.min(todo.length, inviteBatchSize);
  const label = !canEmail ? (todo.length > inviteBatchSize ? im.linksForFirst : im.linksForAll(count)) : todo.length > inviteBatchSize ? im.inviteFirst : im.inviteAll(count);
  const warningId = useId();
  const warning = noSeats ? <><b>{im.noSeats}</b>{' '}{billingLink && props.canRevoke ? <>{im.noSeatsRest}{' '}<a href="/settings/billing">{im.changePlanInline}</a>.</> : im.noSeatsAdmin}</>
    : seatsLeft !== null && count > seatsLeft ? <><b>{im.fewSeats(seatsLeft)}</b>{' '}{im.listedSeatsRest}{billingLink && <>{' '}<a href="/settings/billing">{im.changePlan}</a></>}</>
      : undefined;

  return <section className="settings-card" aria-labelledby="import-people-heading">
    <div className="section-heading"><div className="heading-with-tip"><h2 id="import-people-heading">{m.peopleHeading}</h2><HelpTip label={m.peopleHeading} text={m.peopleWhy} /></div><p>{m.peopleHelp}</p></div>
    <div className="settings-body">
      {failed && <p role="alert" className="error-copy">{m.peopleFailed}{' '}
        <button type="button" className="link-action" onClick={onRetry}>{m.peopleRetry}</button></p>}
      {(agentsFailed || data.loadFailed) && <p role="alert" className="error-copy">{im.loadFailed}{' '}
        <button type="button" className="link-action" onClick={() => { if (agentsFailed) onRetryAgents?.(); if (data.loadFailed) data.onReload(); }}>{im.tryAgain}</button></p>}
      {(head !== '' || (canInvite && todo.length > 0)) && <div ref={all} className="inv-all">
        {head !== '' && <p ref={said} role="status" tabIndex={-1}>{head}</p>}
        {links.length > 1 && <CopyButton value={links.join('\n')} copiedText={im.copiedAll(links.length)}>{im.copyAll}</CopyButton>}
        {canInvite && todo.length > 0 && <>
          <p>{canEmail ? im.notHereYet(todo.length) : im.noMail}</p>
          <button type="button" aria-disabled={noSeats || sending || undefined} aria-describedby={noSeats ? warningId : undefined} onClick={() => void inviteEveryone()}>{sending ? (canEmail ? im.sending : im.makingLinks) : label}</button>
        </>}
      </div>}
      {canInvite && todo.length > 0 && warning && <p className="warning-note" id={warningId}>{warning}</p>}
      {failure && <p role="alert" className="error-copy">{failure}</p>}
      {people.length > 0 && <ul className="import-people">
        {people.map((person) => <Person key={person.external_id} {...props} person={person} active={active} known={known} state={rows[person.external_id] ?? {}} setRow={setRow}
          invite={open.get(person.email.toLowerCase())} member={members.has(person.email.toLowerCase())} />)}
      </ul>}
    </div>
  </section>;
}

function Person({ person, active, known, invite, member, state, setRow, data, imported, busy, canInvite = false, canRevoke = false, myPermissions, onLink, onUnlink }:
  ImportPeopleProps & { person: ImportPerson; active: TeamMember[]; known: boolean; invite?: Invite; member: boolean; state: RowState; setRow: (id: string, change: RowState) => void }) {
  const { canEmail, seatsLeft, actions, roles = [] } = data;
  const id = person.external_id;
  const linked = active.find((agent) => agent.id === person.linked_agent_id);
  const email = person.email.toLowerCase();
  const status = useRef<HTMLSpanElement>(null);
  const inviteButton = useRef<HTMLButtonElement>(null);
  // Revoke brings Invite back to this row: the focus goes to it once it is there.
  useEffect(() => {
    if (state.backToInvite && !invite && inviteButton.current) { inviteButton.current.focus(); setRow(id, { backToInvite: false }); }
  }, [state.backToInvite, invite, id, setRow]);
  useEffect(() => {
    if (state.focusState && invite) { status.current?.focus(); setRow(id, { focusState: false }); }
  }, [state.focusState, invite, id, setRow]);

  // act runs a row's button once; a refusal shows in the row and the button stays.
  const act = async (run: () => Promise<RowState>) => {
    if (state.busy) return;
    setRow(id, { busy: true, error: undefined });
    try {
      setRow(id, { item: undefined, ...await run(), busy: false });
    } catch (error) {
      setRow(id, { busy: false, error: inviteRefusal(error, messages.settingsActionFailed) });
    }
  };
  const send = (delivery: InviteDelivery) => act(async () => {
    const made = await actions.one.mutateAsync({ emails: [person.email], delivery });
    const one = made.items[0];
    if (one?.url) return { url: one.url, fresh: true };
    if (one?.outcome === 'invited') return { url: undefined, focusState: true };
    return { item: one, error: one && !outcomeText(one, delivery === 'link') ? one.message : undefined };
  });
  const resend = (open: Invite, delivery: InviteDelivery) => act(async () => {
    const made = await actions.resend.mutateAsync({ id: open.id, delivery });
    if (delivery === 'email') return { url: undefined, focusState: true };
    return made.url ? { url: made.url, listed: false, note: im.earlierWork, fresh: true } : { error: im.makeNewOne };
  });
  const revoke = (open: Invite) => act(async () => {
    await actions.revoke.mutateAsync(open.id);
    return { url: undefined, backToInvite: true };
  });

  const word = linked ? m.personLinked(agentName(linked)) : person.pending && imported ? m.personLinking : invite && invite.state !== 'joined' && invite.state !== 'revoked' && invite.state !== 'expired' ? im.inviteState[invite.state] : m.personNotLinked;
  const invited = !linked && !(person.pending && imported) && invite;
  const reason = invited && invite.state === 'not_sent' ? im.sendErrors[invite.send_error ?? 'refused'] : undefined;
  const may = invite ? canInvite && mayGive(invite, roles, myPermissions) : false;
  const off = state.busy || undefined;
  const button = (label: string, name: string, run: () => void, ref?: React.Ref<HTMLButtonElement>) =>
    <button type="button" ref={ref} aria-label={name} aria-disabled={off} onClick={run}>{label}</button>;
  const resendable = may && invite && canEmail && invite.state !== 'sending';
  const newLink = may && invite && !state.url && (!canEmail || invite.state === 'not_sent' || invite.state === 'link_made');
  const offerInvite = known && !linked && !member && !invite && email.includes('@') && canInvite;

  // Linking is the next thing done about this person: what an invite said before it is cleared.
  const quiet = () => setRow(id, { error: undefined, item: undefined });

  return <li>
    <div className="import-person">
      <span className="import-person-name">{person.name}</span>
      <span className="muted-copy">{person.email}{person.active ? '' : ` · ${m.personInactive}`}</span>
    </div>
    <span ref={status} tabIndex={-1} className="import-person-state" data-linked={linked ? true : undefined}>
      {invited && <span className="sr-only">{person.name}: </span>}{word}{linked && person.pending && imported && <small className="muted-copy"> · {m.movingReplies}</small>}
    </span>
    {(reason || state.url || state.item || state.error) && <div className="import-invite-link">
      {reason && <p className="error-copy">{reason}</p>}
      {state.item && <p>{outcomeText(state.item, !canEmail)}</p>}
      {state.url && (state.listed ? <ListedLink url={state.url} email={person.email} /> : <InviteLink url={state.url} email={person.email} note={state.note} fresh={state.fresh} onFresh={() => setRow(id, { fresh: false })} />)}
      {state.error && <p role="alert" className="error-copy">{state.error}</p>}
    </div>}
    <div className="button-row">
      {linked ? <button type="button" aria-label={m.unlinkLabel(person.name)} onClick={() => { quiet(); onUnlink(id); }} disabled={busy}>{m.unlink}</button>
        : <LinkTo person={person} agents={active} busy={busy} onLink={(externalId, agentId) => { quiet(); onLink(externalId, agentId); }} />}
      {offerInvite && button(canEmail ? im.invite : im.makeLink, canEmail ? im.inviteByEmail(person.name) : im.makeLinkOf(person.name), () => void send(canEmail ? 'email' : 'link'), inviteButton)}
      {offerInvite && canEmail && state.item?.outcome === 'email_limit' && seatsLeft !== 0 && button(im.makeLink, im.makeLinkOf(person.name), () => void send('link'))}
      {!linked && invite && resendable && (invite.state === 'link_made'
        ? button(im.sendByEmail, im.sendByEmailOf(person.name), () => void resend(invite, 'email'))
        : button(im.resend, im.resendOf(person.name), () => void resend(invite, 'email')))}
      {!linked && invite && newLink && button(im.copyNewLink, im.copyNewLinkOf(person.name), () => void resend(invite, 'link'))}
      {!linked && invite && canRevoke && button(im.revokeInvite, im.revokeInviteOf(person.name), () => void revoke(invite))}
    </div>
  </li>;
}

function LinkTo({ person, agents, busy, onLink }: { person: ImportPerson; agents: TeamMember[]; busy?: boolean; onLink: ImportPeopleProps['onLink'] }) {
  const [agentId, setAgentId] = useState('');
  const id = useId();
  if (agents.length === 0) return null;
  return <>
    <label htmlFor={id} className="sr-only">{m.linkTo(person.name)}</label>
    <select id={id} value={agentId} onChange={(event) => setAgentId(event.target.value)} disabled={busy}>
      <option value="">{m.chooseAgent}</option>
      {agents.map((agent) => <option key={agent.id} value={agent.id}>{agentName(agent)}</option>)}
    </select>
    <button type="button" aria-label={m.linkLabel(person.name)} onClick={() => onLink(person.external_id, agentId)} disabled={busy || !agentId}>{m.link}</button>
  </>;
}
