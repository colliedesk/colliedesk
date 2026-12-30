import type { FormEvent } from 'react';
import type { InvitePreview } from '../../api/schemas';
import { browserTimeZone, formatDate, formatMonthDay } from '../../lib/format-date';
import { messages } from '../../messages';
import { signInMessages } from './sign-in-messages';
import { LogoMark } from '../../ui/logo';
import { inviteMessages as copy } from './invite-messages';
import { useNameFields } from './name-fields';
import type { PersonName } from './name-fields';
import { SlowNote } from './slow-note';
import './auth.css';

interface InvitePageProps {
  preview: InvitePreview;
  // cloud is true where a person signs in with a code sent to their email; elsewhere only by links.
  cloud: boolean;
  pending?: boolean;
  // planLimited: redeem answered that the workspace has no free seat; the link stays usable.
  planLimited?: boolean;
  // failed: redeem refused the link for another reason, so it is dead and Join goes.
  failed?: boolean;
  // notOpened: why Join did not go through although the link may still work; Join stays.
  notOpened?: string;
  // onJoin gets the name of the person who joins.
  onJoin?: (name: PersonName | undefined) => void;
  // The person is not signed in yet, so dates read in the browser's own timezone.
  timeZone?: string;
  now?: Date;
}

// The invite page (Paper "05 Access"): A2-a and A2-d join a workspace with the person's name, A2-b says it has no free seat, A2-c says why
// the link no longer works. A pairing link, a hand-off and an unknown token keep RedeemPage.
export function InvitePage({ preview, cloud, pending = false, planLimited = false, failed = false, notOpened, onJoin, timeZone = browserTimeZone(), now = new Date() }: InvitePageProps) {
  const workspace = preview.workspace_name;
  const { fields, read } = useNameFields({ autoFocus: preview.state === 'pending' });
  const join = (event: FormEvent) => {
    event.preventDefault();
    // Without a free seat the fields give way to why; the name typed before goes with the next try.
    const name = read();
    if (name || planLimited) onJoin?.(name);
  };
  // null where the inviter was deactivated: nobody is named then.
  const named = preview.invited_by;
  const inviter = named || copy.anAdmin;
  const short = !named || inviter.includes('@') ? inviter : inviter.split(/\s+/)[0];
  const until = formatDate(preview.expires_at, timeZone, now).replace(/\s/g, ' ');
  return (
    <main className="redeem-page invite-page">
      <section className="redeem-panel">
        <div className="brand-lockup"><LogoMark size={20} /><span>{messages.brand}</span></div>
        {preview.state === 'pending' && failed && !planLimited ? <>
          <h1>{copy.noLongerWorks}</h1>
          <p role="alert" className="error-copy">{signInMessages.invalidLink}</p>
          <a className="secondary-action" href="/">{copy.alreadyJoined}</a>
        </> : preview.state === 'pending' ? <>
          <h1>{copy.joinTitle(workspace)}</h1>
          {named && <p>{copy.invitedBy(named)}</p>}
          {planLimited ? <p role="status" className="warn-copy">{copy.noSeat(workspace, inviter, until)}</p> : <ul className="invite-facts" aria-label={copy.factsLabel}>
            <li><span>{copy.yourEmail}</span><span>{preview.email}</span></li>
            <li><span>{copy.role(preview.roles.length)}</span><span>{preview.roles.join(', ')}</span></li>
            <li><span>{copy.expires}</span><span>{until}</span></li>
          </ul>}
          {notOpened && !planLimited && <p role="alert" className="error-copy">{notOpened}</p>}
          <form className="name-form" onSubmit={join} noValidate>
            {!planLimited && fields}
            <button className="primary-action" type="submit" disabled={pending}>{pending ? copy.joining : planLimited ? copy.tryAgain : copy.join(workspace)}</button>
          </form>
          <SlowNote waiting={pending} />
          {!planLimited && <p className="invite-footnote">{cloud ? copy.footnoteCloud(preview.email, short) : copy.footnoteLinks(short)}</p>}
        </> : <>
          <h1>{copy.noLongerWorks}</h1>
          <p>{preview.state === 'expired' ? (named ? copy.expired(workspace, formatMonthDay(preview.expires_at, timeZone, now), named) : copy.expiredAskAdmin(workspace, formatMonthDay(preview.expires_at, timeZone, now)))
            : preview.state === 'revoked' ? (named ? copy.revoked(workspace, named) : copy.revokedAskAdmin(workspace))
              : cloud ? copy.usedCloud(workspace) : named ? copy.usedLinks(workspace, named) : copy.usedAskAdmin(workspace)}</p>
          {/* The app's root signs a browser in where it can: the inbox with a session, else the sign-in page. */}
          {preview.state === 'used'
            ? <a className="primary-action" href="/">{copy.signIn}</a>
            : <a className="secondary-action" href="/">{copy.alreadyJoined}</a>}
        </>}
      </section>
    </main>
  );
}

// LinkPageLoading holds the card while the page asks what a link is, so a person never reads one page's
// words before the other's. label names the wait for screen readers.
export function LinkPageLoading({ label }: { label?: string }) {
  return (
    <main className="redeem-page invite-page" aria-busy="true">
      <section className="redeem-panel"><div className="brand-lockup"><LogoMark size={20} /><span>{messages.brand}</span></div>
        {label && <p role="status" className="sr-only">{label}</p>}<SlowNote waiting /></section>
    </main>
  );
}
