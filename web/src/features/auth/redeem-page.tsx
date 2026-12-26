import { useEffect, useRef } from 'react';
import type { ReactNode } from 'react';
import type { WorkspaceChoice } from '../../api/schemas';
import { messages } from '../../messages';
import { signInMessages } from './sign-in-messages';
import { signupMessages } from './signup-messages';
import { lazyPart, Part, PartUnavailable } from '../../ui/lazy-part';
import { LogoMark, LogoWordmark } from '../../ui/logo';
import { SlowNote } from './slow-note';
import './auth.css';

// The workspace chooser's rows are a chunk of their own, asked for as soon as cloud sign-in is on.
export const chooserPart = lazyPart(() => import('./workspace-chooser'));

interface RedeemPageProps {
  token: string;
  pending?: boolean;
  failed?: boolean;
  // refused means the server said the link does not work: the page (given no token then) says so and offers what
  // does work, never the same link again. notOpened is why a link that may still work was not opened.
  refused?: boolean;
  notOpened?: string;
  // planLimited means the link is valid but the workspace's plan has no free agent seat.
  planLimited?: boolean;
  onRedeem?: () => void;
  cloudEnabled?: boolean;
  // signupEnabled adds the line that tells a new customer the same sign-in creates a workspace.
  signupEnabled?: boolean;
  cloudSignIn?: ReactNode;
  workspaces?: WorkspaceChoice[];
  onSelectWorkspace?: (slug: string) => void;
  // onCreateWorkspace names a new workspace instead of opening one; given only when the email can start a trial.
  onCreateWorkspace?: () => void;
  // creating is true once the person chose that: the page is then on the naming step, not on the list.
  creating?: boolean;
  // signedInEmail is the verified email the workspaces were found for; onUseAnotherEmail ends that sign-in and
  // returns to the email step. openingWorkspace is the slug whose sign-in is on its way.
  signedInEmail?: string;
  onUseAnotherEmail?: () => void;
  openingWorkspace?: string;
  // buying is the plan a visitor came from the website to buy; the page then greets a buyer.
  buying?: string;
  // signedOut is true when the browser arrived here because its session ended.
  signedOut?: boolean;
  // trial is true for the website's "Start free trial" link; the page then greets a new team.
  trial?: boolean;
  // hostedCloud is true on Colliedesk Cloud (cloud sign-in with billing), whose status page the page links.
  hostedCloud?: boolean;
  // signingUp is true while the cloud sign-in shows the form that names a new workspace: the email and its code
  // are done, so the page drops the email step's words and keeps one title.
  signingUp?: boolean;
}

export function RedeemPage({
  token, pending, failed, refused = false, notOpened = signInMessages.linkNotOpened, planLimited = false, onRedeem, cloudEnabled = false, signupEnabled = false, cloudSignIn, workspaces = [], onSelectWorkspace,
  signedInEmail, onUseAnotherEmail, openingWorkspace, buying, signedOut = false, trial = false, hostedCloud = false, signingUp = false,
  onCreateWorkspace, creating = false,
}: RedeemPageProps) {
  const choosing = !token && cloudEnabled && workspaces.length > 0 && !creating;
  const buyer = !token && cloudEnabled && buying !== undefined;
  // A new team can only start a trial where sign-up is on; a buy link wins, since the buyer pays at once.
  const newTeam = !token && cloudEnabled && signupEnabled && trial && !buyer;
  const naming = !token && cloudEnabled && (signingUp || creating) && !choosing;
  // Back on the list from the naming step, the focus goes to the list's title not to the page's body.
  const listTitle = useRef<HTMLHeadingElement>(null);
  useEffect(() => (creating ? () => listTitle.current?.focus() : undefined), [creating]);
  // The step changes under the person once the code is entered: the focus goes to its title, so a screen reader
  // says where they are instead of nothing (it would otherwise fall to the page's body).
  const namingTitle = useRef<HTMLHeadingElement>(null);
  useEffect(() => { if (naming) namingTitle.current?.focus(); }, [naming]);
  // The button that had the focus is gone with the link: the focus goes to the words that say why.
  const refusedNote = useRef<HTMLParagraphElement>(null);
  useEffect(() => { if (refused) refusedNote.current?.focus(); }, [refused]);
  return (
    <main className="redeem-page signin-split">
      <div className="signin-brand">
        <div className="signin-brand-lockup"><LogoMark size={40} /><LogoWordmark /></div>
        <p className="signin-tagline">{signInMessages.signInTagline}</p>
        <p className="signin-status">
          <a href={signInMessages.gaGuaranteesURL} target="_blank" rel="noreferrer">{signInMessages.gaGuarantees}</a>
          {hostedCloud && <>{' · '}<a href={signInMessages.statusURL} target="_blank" rel="noreferrer">{signInMessages.serviceStatus}</a></>}
          {signupEnabled && <>{' · '}<a href={signInMessages.pricingURL} target="_blank" rel="noreferrer">{signInMessages.pricingLink}</a></>}
        </p>
        <p className="signin-footnote">{signInMessages.signInFootnote}</p>
      </div>
      <section className="redeem-panel">
        <div className="brand-lockup"><LogoMark size={36} /><span>{messages.brand}</span></div>
        {/* Said until the sign-in under it moves on or fails for a reason of its own. */}
        {refused && !failed && !choosing && !naming && <p ref={refusedNote} role="alert" tabIndex={-1} className="error-copy link-refused">{signInMessages.invalidLink}</p>}
        {signedOut && <p role="alert" className="muted-copy">{signInMessages.signedOutCloud}</p>}
        {choosing ? <>
          {/* The person is already identified: the page names the email and offers another, and asks for nothing. */}
          <h1 ref={listTitle} tabIndex={-1}>{signInMessages.chooseWorkspace}</h1>
          {signedInEmail && <p>{`${messages.signedInWith(signedInEmail)}. `}
            <button type="button" className="link-action" onClick={onUseAnotherEmail} disabled={pending}>{signInMessages.useAnotherEmail}</button></p>}
        </> : naming ? <>
          {/* The email is verified and has no workspace: the one title is the step the person is on. */}
          <h1 ref={namingTitle} tabIndex={-1}>{signupMessages.signupHeading}</h1>
          {buyer && buying === 'founding' && <p className="signin-offer">{signInMessages.buyingFoundingOffer}</p>}
          <p className="muted-copy">{signInMessages.workspaceExplained}</p>
        </> : <>
          {/* Without a link in hand, cloud sign-in is an emailed code, so the page is titled as a sign-in. */}
          <h1>{buyer ? signInMessages.buyingTitle(buying) : newTeam ? signInMessages.cloudTrialTitle : !token && cloudEnabled ? messages.cloudSignInTitle : signInMessages.openSecureLink}</h1>
          {buyer && buying === 'founding' && <p className="signin-offer">{signInMessages.buyingFoundingOffer}</p>}
          <p>{buyer ? signInMessages.buyingExplanation : newTeam ? signInMessages.cloudTrialExplanation : !token && cloudEnabled ? signInMessages.cloudSignInExplanation : signInMessages.redeemExplanation}</p>
          {(buyer || newTeam) && <p className="muted-copy">{signInMessages.workspaceExplained}</p>}
        </>}
        {!token && !cloudEnabled && !refused && <p className="muted-copy">{signInMessages.requestLink}</p>}
        {!token && cloudEnabled && <div className="cloud-sign-in">
          {choosing ? <>
            <Part part={chooserPart} failed={<PartUnavailable />} render={({ WorkspaceChooser }) =>
              <WorkspaceChooser workspaces={workspaces} opening={openingWorkspace} pending={pending} onSelect={onSelectWorkspace} onCreate={onCreateWorkspace} />} />
            {/* The sign-in that opens the chosen workspace runs out of sight under the list. */}
            {openingWorkspace && <div hidden>{cloudSignIn}</div>}
          </> : cloudSignIn}
          {/* The words of the email step, said only until the identity provider has vouched for the email. */}
          {!naming && <>
            {newTeam && workspaces.length === 0 && <p className="muted-copy">{signInMessages.cloudTrialWorkspace}</p>}
            {(newTeam || buyer) && workspaces.length === 0 && <p className="muted-copy">{signInMessages.cloudTrialSignInInstead}</p>}
            {/* A person whose link was refused belongs to a team already: no trial of their own, no other link to open. */}
            {!refused && !buyer && !newTeam && signupEnabled && workspaces.length === 0 && <p className="muted-copy">{signInMessages.cloudNewHere}</p>}
            {!refused && !buyer && !newTeam && <p className="muted-copy">{signInMessages.oneTimeLinkInstead}</p>}
          </>}
          {/* Where a visitor can start a workspace, the page says what they agree to. */}
          {signupEnabled && <p className="muted-copy signin-consent">{signInMessages.consentBefore}
            <a href={signInMessages.termsURL} target="_blank" rel="noreferrer">{signInMessages.consentTerms}</a>{signInMessages.consentAnd}
            <a href={signInMessages.privacyURL} target="_blank" rel="noreferrer">{signInMessages.consentPrivacy}</a>.</p>}
        </div>}
        {failed && workspaces.length === 0 && <p role="alert" className="error-copy">
          {token ? (planLimited ? signInMessages.linkPlanLimited : notOpened) : signInMessages.cloudSignInFailed}
        </p>}
        {token && <button className="primary-action" type="button" onClick={onRedeem} disabled={pending}>
          {pending ? signInMessages.redeeming : messages.continue}
        </button>}
        {token && <SlowNote waiting={pending === true} />}
      </section>
    </main>
  );
}
