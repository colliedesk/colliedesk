import { SignIn, useAuth, useClerk } from '@clerk/clerk-react';
import { useCallback, useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { markSignInFormReady } from '../../lib/sign-in-ready';
import { clerkAppearance } from './clerk-appearance';

// The words ClerkSession says itself; each caller passes its own, so the operator console never loads the
// workspace app's messages.
export interface ClerkSessionCopy {
  signingOut: string;
  signOutFailed: string;
  tryAgain: string;
  signingIn: string;
  retry: string;
}

// What a refused identity is offered: leave signs the identity provider session out (so the next sign-in is
// not the same person again), getToken fetches a fresh session token.
export interface RefusedIdentity {
  leave: () => Promise<void>;
  getToken: () => Promise<string>;
  signOutFailed: boolean;
  // known is the name the identity provider has for this person, empty where it has none.
  known: { first: string; last: string };
}

// What a person chose on the page's own form (cloud-sign-in-start.tsx): their email and Continue, or Google.
export type SignInStart = { emailAddress: string; google?: never } | { google: true; emailAddress?: never };

// How long Clerk's button is waited for once its form is drawn, and how long a press stays out of sight.
const pressWithinMs = 5_000;
const revealAfterPressMs = 2_000;

export interface ClerkSessionProps {
  copy: ClerkSessionCopy;
  // onSessionToken hands the identity provider's session token to Colliedesk; isRefused tells its refusal
  // of this identity (shown by refused) from a failure worth retrying.
  onSessionToken: (token: string) => Promise<void>;
  isRefused: (error: unknown) => boolean;
  refused: (identity: RefusedIdentity) => ReactNode;
  // endSession is true right after the Colliedesk session ended: an identity session still open in
  // this browser is signed out before anything is exchanged, or the same person would be signed
  // straight back in without a code.
  endSession?: boolean;
  // placeholder stands where the form will be while Clerk loads and until it has drawn the form;
  // without one, the page says copy.signingIn until Clerk has loaded.
  placeholder?: ReactNode;
  // start mounts Clerk's form again with what was chosen and presses its button for the person, once.
  // onReady: the form is drawn. onReveal: it must be on screen now (it was pressed and answered, this shows
  // something other than the form, or it could not be pressed: then unpressed is true). onFailed: Clerk cannot
  // load. Pass stable functions.
  start?: SignInStart;
  onReady?: () => void;
  onReveal?: (unpressed: boolean) => void;
  onFailed?: () => void;
}

// pressStart presses the button of Clerk's first step that stands for the choice, once that form is drawn, not
// busy and, for an email, holds that email: a remounted form draws a moment after React mounts it.
function pressStart(form: HTMLElement, start: SignInStart): boolean {
  const button = form.querySelector<HTMLButtonElement>(`.cl-signIn-start ${start.google ? '.cl-socialButtonsBlockButton__google' : '.cl-formButtonPrimary'}`);
  if (!button || button.disabled || button.getAttribute('aria-disabled') === 'true') return false;
  if (!start.google && form.querySelector<HTMLInputElement>('.cl-signIn-start input.cl-formFieldInput')?.value !== start.emailAddress) return false;
  button.click();
  return true;
}

// The page Clerk returns to after sign-in: this one, without the signed-out marker, so the reload
// after a completed sign-in never ends the new session.
function returnAddress() {
  const search = new URLSearchParams(window.location.search);
  search.delete('signed_out');
  const query = search.toString();
  return `${window.location.pathname}${query ? `?${query}` : ''}`;
}

// ClerkSession is the identity provider's sign-in form and the hand-over of its session token, inside a
// ClerkProvider: the workspace app's cloud sign-in and the operator console's both use it.
export function ClerkSession({ copy, onSessionToken, isRefused, refused, endSession = false, placeholder, start, onReady, onReveal, onFailed }: ClerkSessionProps) {
  const { getToken, isLoaded, isSignedIn } = useAuth();
  const clerk = useClerk();
  const exchanged = useRef(false);
  // The email chosen on the page's own form is for one sign-in: a form drawn again after somebody signed in
  // (another account) starts empty.
  const [used, setUsed] = useState(false);
  const [failed, setFailed] = useState(false);
  const [refusal, setRefusal] = useState(false);
  const [signOutFailed, setSignOutFailed] = useState(false);
  // Checked once, when Clerk has loaded: a sign-in completed on this page afterwards is kept.
  const [ending, setEnding] = useState(endSession);
  const ended = useRef(false);
  // Not the session being ended: nobody signed in with that email.
  useEffect(() => { if (isSignedIn && !ending) setUsed(true); }, [ending, isSignedIn]);
  const [formShown, setFormShown] = useState(false);
  // Once Clerk's form shows (its UI loads after isLoaded), what the page held back (product analytics)
  // may download, and the placeholder gives way to the form.
  useEffect(() => {
    if (!isLoaded) return undefined;
    const shown = () => document.querySelector('.cl-formButtonPrimary, .cl-socialButtonsBlockButton, .cl-formFieldInput') !== null;
    const ready = () => { setFormShown(true); markSignInFormReady(); };
    if (shown()) { ready(); return undefined; }
    const watch = new MutationObserver(() => { if (shown()) { watch.disconnect(); ready(); } });
    watch.observe(document.body, { childList: true, subtree: true });
    return () => watch.disconnect();
  }, [isLoaded]);

  // The drawn form stands in this element; the press and what follows it are read from there.
  const form = useRef<HTMLDivElement>(null);
  const pressed = useRef<SignInStart>(undefined);
  useEffect(() => {
    const root = form.current;
    if (!start || !formShown || !root) return undefined;
    const reveal = () => { stop(); onReveal?.(pressed.current !== start); };
    let deadline = window.setTimeout(reveal, pressed.current === start ? revealAfterPressMs : pressWithinMs);
    // Read on a timer: a field's value changes without a mutation to watch.
    const watch = window.setInterval(() => {
      if (pressed.current !== start) {
        if (!pressStart(root, start)) return;
        pressed.current = start;
        window.clearTimeout(deadline);
        deadline = window.setTimeout(reveal, revealAfterPressMs);
      } else if (!root.querySelector('.cl-signIn-start')) reveal();
    }, 100);
    function stop() { window.clearInterval(watch); window.clearTimeout(deadline); }
    return stop;
  }, [formShown, onReveal, start]);
  useEffect(() => { if (formShown) onReady?.(); }, [formShown, onReady]);
  const loadFailed = clerk.status === 'error';
  useEffect(() => { if (loadFailed) onFailed?.(); }, [loadFailed, onFailed]);
  // Anything this shows other than the form is for the person to see.
  const other = signOutFailed || refusal || failed || (isLoaded && isSignedIn === true && !ending);
  useEffect(() => { if (other) onReveal?.(false); }, [onReveal, other]);

  const endOpenSession = useCallback(async () => {
    try {
      await clerk.signOut();
      setSignOutFailed(false);
      setEnding(false);
    } catch {
      setSignOutFailed(true);
    }
  }, [clerk]);
  useEffect(() => {
    if (!ending || !isLoaded || ended.current) return;
    ended.current = true;
    if (isSignedIn) void endOpenSession();
    else setEnding(false);
  }, [endOpenSession, ending, isLoaded, isSignedIn]);

  useEffect(() => {
    if (ending || !isLoaded || !isSignedIn || exchanged.current || failed || refusal) return;
    exchanged.current = true;
    void getToken().then((token) => {
      if (!token) throw new Error('Clerk did not return a session token');
      return onSessionToken(token);
    }).catch((error: unknown) => {
      exchanged.current = false;
      if (isRefused(error)) setRefusal(true);
      else setFailed(true);
    });
  }, [ending, failed, getToken, isLoaded, isRefused, isSignedIn, onSessionToken, refusal]);

  const leave = useCallback(async () => {
    try {
      await clerk.signOut();
      setSignOutFailed(false);
      setRefusal(false);
    } catch {
      setSignOutFailed(true);
    }
  }, [clerk]);
  // Clerk session tokens live for about a minute, so a token for a later step is fetched when it is sent.
  const freshToken = useCallback(async () => {
    const token = await getToken();
    if (!token) throw new Error('Clerk did not return a session token');
    return token;
  }, [getToken]);

  if (ending) return signOutFailed ? <div className="cloud-signup">
    <p role="alert" className="error-copy">{copy.signOutFailed}</p>
    <button type="button" onClick={() => void endOpenSession()}>{copy.tryAgain}</button>
  </div> : <p>{copy.signingOut}</p>;
  if (refusal) return refused({ leave, getToken: freshToken, signOutFailed, known: { first: clerk.user?.firstName ?? '', last: clerk.user?.lastName ?? '' } });
  if (failed) return <button type="button" onClick={() => setFailed(false)}>{copy.retry}</button>;
  if (!isLoaded) return placeholder ?? <p>{copy.signingIn}</p>;
  if (isSignedIn) return <p>{copy.signingIn}</p>;
  // Stay on this page after sign-in (Clerk would otherwise go to "/" and unmount this component
  // before the exchange). withSignUp lets a person who has no Clerk identity yet sign in with a
  // code; the server still admits only the emails it knows.
  const here = returnAddress();
  // initialValues is read when the form mounts, so an email chosen on the page's own form mounts it again.
  const email = used ? undefined : start?.emailAddress;
  const signIn = <SignIn key={email ?? ''} initialValues={email === undefined ? undefined : { emailAddress: email }}
    routing="hash" withSignUp forceRedirectUrl={here} signUpForceRedirectUrl={here} appearance={clerkAppearance()} />;
  if (!placeholder) return signIn;
  // Clerk draws its form a moment after it has loaded: it is drawn hidden, under the placeholder.
  return <>{!formShown && placeholder}<div ref={form} hidden={!formShown}>{signIn}</div></>;
}
