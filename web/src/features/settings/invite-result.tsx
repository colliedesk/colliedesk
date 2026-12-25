import { useEffect, useRef } from 'react';
import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';
import type { InviteBatchItem } from '../../api/invites';
import type { Invite } from '../../api/schemas';
import { formatDate } from '../../lib/format-date';
import { messages } from '../../messages';
import { CopyButton } from './copy-button';
import { InviteLink, ListedLink } from './invite-link';
import { invitesMessages as m } from './invites-messages';
import { emailedLine, inviteRefusal, revokedInvite } from './use-invites';
import type { InvitesSectionData, LastPress, RowState } from './use-invites';

const address = (item: InviteBatchItem) => item.email ?? item.input;

// headline is the first line about the last press: by email it follows the list until nothing is on its way; a link press says
// that the links show once.
export function headline(last: LastPress, invites: readonly Invite[]): string {
  const invited = last.items.filter((item) => item.outcome === 'invited');
  const not = last.items.length - invited.length;
  const nobody = () => m.noneInvited(not, last.items[0] ? address(last.items[0]) : '');
  if (invited.length === 0) return nobody();
  if (last.delivery === 'link') {
    const made = invited.filter((item) => item.url);
    const left = made.filter((item) => !revokedInvite(invites, item.invite?.id)).length;
    return made.length === 0 ? m.linksShownOnce : left > 0 ? m.linksMade(left) : not > 0 ? m.notInvited(not) : '';
  }
  const states = invited.map((item) => invites.find((invite) => invite.id === item.invite?.id)?.state ?? item.invite?.state).filter((state) => state !== 'revoked');
  // Every invite of the press was revoked: the line speaks of the people still shown.
  if (states.length === 0) return not > 0 ? m.notInvited(not) : '';
  const failed = states.filter((state) => state === 'not_sent').length;
  const sent = states.length - failed;
  const said = states.includes('sending') ? m.onTheirWay(states.length) : failed === 0 ? m.sent(sent) : sent > 0 ? m.sentSomeFailed(sent, failed) : m.noneSent(failed);
  return not > 0 ? `${said} ${m.notInvited(not)}` : said;
}

// FocusedLine is what a row says once its button did its work: the button is gone, so the focus comes here.
function FocusedLine({ text, fresh, onFresh }: { text: string; fresh?: boolean; onFresh: () => void }) {
  const line = useRef<HTMLParagraphElement>(null);
  useEffect(() => { if (fresh) { line.current?.focus(); onFresh(); } }, [fresh, onFresh]);
  return <p ref={line} role="status" tabIndex={-1}>{text}</p>;
}

interface InviteResultProps {
  data: InvitesSectionData;
  timezone: string;
  canManageRoles: boolean;
  mayGive: (invite: Invite) => boolean;
  // noSeats is the id of the no-seats line, when there is none left.
  noSeats?: string;
  onPeople?: () => void;
  // onInvited takes an address out of the box, once a row's button invited it.
  onInvited: (input: string) => void;
}

// InviteResult is what happened to the last press: one line, then only the addresses that need something (by link, every
// person with their link first).
export function InviteResult({ data, timezone, canManageRoles, mayGive, noSeats, onPeople, onInvited }: InviteResultProps) {
  const { last, setLast, actions, invites } = data;
  const section = useRef<HTMLElement>(null);
  const head = useRef<HTMLParagraphElement>(null);
  const members = last?.items.filter((item) => item.outcome === 'already_member') ?? [];
  const agents = useQuery({ queryKey: ['agents'], queryFn: api.agents, enabled: canManageRoles && members.length > 0 });
  const text = last ? headline(last, invites) : '';
  const focus = last?.focus;
  useEffect(() => {
    if (!focus) return;
    if (focus === 'head') head.current?.focus();
    // Copy all beside the headline, or the one Copy of the one link.
    else (section.current?.querySelector<HTMLElement>('.inv-result-head button') ?? section.current?.querySelector<HTMLElement>('.inv-link button'))?.focus();
    setLast((press) => press && { ...press, focus: undefined });
  }, [focus, setLast]);

  const setRow = (input: string, change: RowState) => setLast((press) => press && { ...press, rows: { ...press.rows, [input]: { ...press.rows[input], ...change } } });
  // act runs a row's button once: its refusal shows under the row and the button stays.
  const act = async (input: string, run: () => Promise<RowState>) => {
    if (last?.rows[input]?.busy) return;
    setRow(input, { busy: true, error: undefined });
    try {
      setRow(input, { ...await run(), busy: false });
    } catch (error) {
      setRow(input, { busy: false, error: inviteRefusal(error, messages.settingsActionFailed) });
    }
  };
  const linkRow = (url: string | null | undefined, inviteId?: string, note?: string): RowState => (url ? { url, inviteId, note, fresh: true } : { error: m.makeNewOne });
  const resend = (item: InviteBatchItem, delivery: 'email' | 'link') => act(item.input, async () => {
    const made = await actions.resend.mutateAsync({ id: item.invite!.id, delivery });
    return delivery === 'link' ? linkRow(made.url, made.invite.id, m.earlierWork) : { emailed: { id: made.invite.id, again: true, until: made.invite.expires_at }, fresh: true };
  });
  const makeLink = (item: InviteBatchItem) => act(item.input, async () => {
    const made = await actions.one.mutateAsync({ emails: [item.input], role_ids: last!.roleIds, delivery: 'link' });
    const one = made.items[0];
    if (!one?.url) return { error: one?.message || messages.settingsActionFailed };
    onInvited(item.input);
    return linkRow(one.url, one.invite?.id);
  });
  const signIn = (item: InviteBatchItem) => act(item.input, async () => {
    const made = await actions.signIn.mutateAsync({ email: item.email!, roleIds: item.member!.role_ids! });
    return linkRow(made.url, made.invite.id, m.signsIn);
  });

  const button = (item: InviteBatchItem, label: string, name: string, run: () => void, off = false) =>
    <button type="button" aria-label={name} aria-disabled={off || last?.rows[item.input]?.busy || undefined} aria-describedby={off ? noSeats : undefined}
      onClick={() => { if (!off) run(); }}>{label}</button>;
  const people = () => (onPeople ? <button type="button" className="link-action" onClick={onPeople}>{m.people_}</button> : <a href="/settings/members">{m.people_}</a>);
  const openPeople = () => (onPeople ? <button type="button" className="link-action" onClick={onPeople}>{m.openPeople}</button> : <a href="/settings/members">{m.openPeople}</a>);

  const row = (item: InviteBatchItem) => {
    const state = last?.rows[item.input] ?? {};
    const email = address(item);
    const byLink = last?.delivery === 'link';
    let what: ReactNode;
    let action: ReactNode;
    let link: ReactNode;
    switch (item.outcome) {
      case 'invited':
        if (item.url) link = <ListedLink url={item.url} email={email} />;
        else {
          what = m.makeNewOne;
          if (item.invite && mayGive(item.invite)) action = button(item, m.copyNewLink, m.copyNewLinkFor(email), () => void resend(item, 'link'));
        }
        break;
      case 'invalid_email': what = m.outcomes.invalid_email; break;
      case 'no_seat': what = m.outcomes.no_seat; break;
      case 'email_limit':
        what = m.outcomes.email_limit;
        action = button(item, m.makeLink, m.makeLinkFor(email), () => void makeLink(item), noSeats !== undefined);
        break;
      case 'already_invited':
        what = byLink || !data.canEmail ? m.outcomes.already_invited_link : m.outcomes.already_invited;
        if (item.invite && mayGive(item.invite)) action = byLink || !data.canEmail
          ? button(item, m.copyNewLink, m.copyNewLinkFor(email), () => void resend(item, 'link'))
          : button(item, m.resend, m.resendFor(email), () => void resend(item, 'email'));
        break;
      case 'already_member': {
        what = <>{m.outcomes.already_member}{' '}{openPeople()}</>;
        const member = item.member;
        const manageable = member && agents.data?.items.some((agent) => agent.id === member.id && agent.manageable);
        if (canManageRoles && manageable && member.role_ids?.length) action = button(item, m.signInLink, m.signInLinkFor(email), () => void signIn(item));
        break;
      }
      case 'deactivated': what = <>{m.outcomes.deactivated}{' '}{people()}{' '}{m.outcomes.deactivatedEnd}</>; break;
    }
    return <li key={item.input}>
      <div>
        <strong>{email}</strong>
        {state.emailed ? <FocusedLine text={emailedLine(invites, state.emailed, formatDate(state.emailed.until, timezone))} fresh={state.fresh} onFresh={() => setRow(item.input, { fresh: false })} /> : what && <p>{what}</p>}
        {state.error && <p role="alert" className="error-copy">{state.error}</p>}
      </div>
      {!state.url && !state.emailed && action}
      {state.url ? <InviteLink url={state.url} email={email} note={state.note} fresh={state.fresh} onFresh={() => setRow(item.input, { fresh: false })} /> : link}
    </li>;
  };

  // By email only the people not invited show here: the others are in the list below. By link every person has a row.
  // A row whose link was revoked since goes, with its link.
  const linkOf = (item: InviteBatchItem) => last?.rows[item.input]?.url ?? item.url;
  const dead = (item: InviteBatchItem) => Boolean(linkOf(item)) && revokedInvite(invites, last?.rows[item.input]?.inviteId ?? item.invite?.id);
  const shown = (last ? (last.delivery === 'link'
    ? [...last.items.filter((item) => item.outcome === 'invited'), ...last.items.filter((item) => item.outcome !== 'invited')]
    : last.items.filter((item) => item.outcome !== 'invited')) : []).filter((item) => !dead(item));
  const links = last?.delivery === 'link' ? shown.flatMap((item) => {
    const url = linkOf(item);
    return url ? [`${address(item)}: ${url}`] : [];
  }) : [];
  return <section ref={section} className={text || shown.length > 0 ? 'inv-result settings-row' : 'inv-result settings-row sr-only'} aria-label={m.lastInvites}>
    <div className="inv-result-head">
      <p ref={head} role="status" tabIndex={-1}>{text}</p>
      {links.length > 1 && <CopyButton value={links.join('\n')} copiedText={m.copiedAll(links.length)}>{m.copyAll}</CopyButton>}
    </div>
    {shown.length > 0 && <ul className="inv-said">{shown.map(row)}</ul>}
  </section>;
}
