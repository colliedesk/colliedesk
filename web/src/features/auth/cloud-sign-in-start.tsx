import { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { ComponentType, FormEvent } from 'react';
import { navigation } from '../../lib/stale-build';
import { messages } from '../../messages';
import { clerkNeededNow } from './clerk-session-hint';
import type { SignInStart } from './clerk-session';
import type { CloudSignInProps } from './cloud-sign-in';
import { chooserPart } from './redeem-page';
import { signInMessages } from './sign-in-messages';
import { SignInLoading } from './sign-in-loading';

export const loadCloudSignIn = () => import('./cloud-sign-in');
const LazyCloudSignIn = lazy(() => loadCloudSignIn().then((module) => ({ default: module.CloudSignIn })));

// A press waiting this long says it is slow (slowLoadAfterMs, not imported: it would add to the first load).
const slowPressMs = 5_000;
// Clerk is downloaded, mounted and answering within this long, or the page says it could not.
const clerkLoadMs = 15_000;

type Props = Omit<CloudSignInProps, 'start' | 'onReady' | 'onReveal' | 'onFailed'> & {
  // quick is true on Colliedesk Cloud, whose Clerk offers exactly what the page's own form does (Google and an
  // emailed code). A self-hosted server may have switched on other ways in Clerk, so it keeps Clerk's form.
  quick: boolean;
  workspace?: string;
  anotherEmail: boolean;
};

// CloudSignInStart stands where Clerk's form does. On Colliedesk Cloud, Clerk (about 370 KB, and its bot check
// keeps probing the network for seconds) is not downloaded until a person touches the page's own form; what they
// typed is then handed to Clerk, which does all of the signing in (docs/internals/auth.md).
export function CloudSignInStart({ quick, workspace, anotherEmail, ...props }: Props) {
  // Decided once: Clerk moves the address's fragment and writes its own cookie while a person signs in, and a
  // second look would throw the sign-in away.
  const [direct] = useState(() => !quick || clerkNeededNow({ hash: window.location.hash, cookie: document.cookie, workspace, anotherEmail }));
  return direct ? <ClerkNow {...props} /> : <SignInStartForm {...props} />;
}

// ClerkNow is Clerk's form as soon as the page is, as a live session, a return from Google or a self-hosted
// server needs it.
function ClerkNow(props: Omit<Props, 'quick' | 'workspace' | 'anotherEmail'>) {
  useEffect(() => { chooserPart.preload(); }, []);
  return <Suspense fallback={<SignInLoading />}><LazyCloudSignIn {...props} /></Suspense>;
}

// Google's four-colour G, as on Clerk's button.
function GoogleMark() {
  return <svg width="16" height="16" viewBox="0 0 24 24" aria-hidden="true">
    <path fill="#4285F4" d="M22.56 12.25c0-.78-.07-1.53-.2-2.25H12v4.26h5.92a5.06 5.06 0 0 1-2.2 3.32v2.77h3.57c2.08-1.92 3.27-4.74 3.27-8.1z" />
    <path fill="#34A853" d="M12 23c2.97 0 5.46-.98 7.28-2.66l-3.57-2.77c-.98.66-2.23 1.06-3.71 1.06-2.86 0-5.29-1.93-6.16-4.53H2.18v2.84A11 11 0 0 0 12 23z" />
    <path fill="#FBBC05" d="M5.84 14.09a6.6 6.6 0 0 1 0-4.18V7.07H2.18a11 11 0 0 0 0 9.86l3.66-2.84z" />
    <path fill="#EA4335" d="M12 5.38c1.62 0 3.06.56 4.21 1.64l3.15-3.15A11 11 0 0 0 2.18 7.07l3.66 2.84C6.71 7.31 9.14 5.38 12 5.38z" />
  </svg>;
}

// The browser's own check lets maria@northwind through; an address a code can reach has a dot after the @.
function emailProblem(input: HTMLInputElement): 'missing' | 'invalid' | undefined {
  const value = input.value.trim();
  if (value === '') return 'missing';
  return input.validity.valid && /@[^@]*\.[^@]+$/.test(value) ? undefined : 'invalid';
}

function SignInStartForm(props: Omit<Props, 'quick' | 'workspace' | 'anotherEmail'>) {
  // How many times Clerk was asked for: 0 until the form is touched.
  const [attempt, setAttempt] = useState(0);
  const [Clerk, setClerk] = useState<ComponentType<CloudSignInProps>>();
  // Trying again takes Clerk off the page for one render first: its library keeps one instance per page, which
  // remounting in the same render would hand back, failed.
  const [retrying, setRetrying] = useState(false);
  // What the person pressed and waits for. Clerk failing before a press is said to nobody (failed, no start).
  const [start, setStart] = useState<SignInStart>();
  const [failed, setFailed] = useState(false);
  const [ready, setReady] = useState(false);
  const [slow, setSlow] = useState(false);
  const [problem, setProblem] = useState<'missing' | 'invalid'>();
  const [revealed, setRevealed] = useState<{ unpressed: boolean }>();
  const chunkFailures = useRef(0);
  const clerkBox = useRef<HTMLDivElement>(null);
  const handing = start !== undefined && !failed;
  const notLoaded = start !== undefined && failed;

  const warm = useCallback(() => setAttempt((count) => count || 1), []);
  useEffect(() => {
    if (!attempt) return undefined;
    let current = true;
    chooserPart.preload();
    loadCloudSignIn().then((module) => { if (current) setClerk(() => module.CloudSignIn); }, (error: unknown) => {
      console.warn('The sign-in could not be loaded', error);
      chunkFailures.current += 1;
      if (current) setFailed(true);
    });
    return () => { current = false; };
  }, [attempt]);
  useEffect(() => { setRetrying(false); }, [retrying]);
  // A press waits out loud: a note when it is slow, a failure when Clerk is still not up.
  const waiting = handing && !revealed;
  useEffect(() => {
    if (!waiting) return undefined;
    const timer = window.setTimeout(() => setSlow(true), slowPressMs);
    return () => window.clearTimeout(timer);
  }, [start, waiting]);
  useEffect(() => {
    if (!waiting || ready) return undefined;
    const timer = window.setTimeout(() => setFailed(true), clerkLoadMs);
    return () => window.clearTimeout(timer);
  }, [ready, start, waiting]);

  const onReady = useCallback(() => { setReady(true); setFailed(false); }, []);
  const onReveal = useCallback((unpressed: boolean) => setRevealed((shown) => shown ?? { unpressed }), []);
  const onFailed = useCallback(() => setFailed(true), []);
  // Clerk took its focus while it was hidden, so it is given again once its form is on screen: the code field,
  // a field it refuses, or the button that could not be pressed for them. Never the email of its first step,
  // where a phone's keyboard would cover what Clerk shows; then the form as a whole takes it.
  useLayoutEffect(() => {
    const box = clerkBox.current;
    if (!revealed || !box || document.activeElement !== document.body) return;
    const button = start?.google ? '.cl-socialButtonsBlockButton__google' : '.cl-formButtonPrimary';
    const target = box.querySelector<HTMLElement>('.cl-otpCodeFieldInput')
      ?? box.querySelector<HTMLElement>('.cl-formFieldInput[aria-invalid="true"]')
      ?? (revealed.unpressed ? box.querySelector<HTMLElement>(`${button}:not(:disabled)`) : null)
      ?? box;
    target.focus();
  }, [revealed, start]);

  const press = (next: SignInStart) => {
    if (failed) {
      // A browser keeps a failed import failed, so a chunk that fails twice needs the page loaded again.
      if (chunkFailures.current > 1) { navigation.reload(); return; }
      setFailed(false);
      setReady(false);
      setRetrying(true);
      setAttempt((count) => count + 1);
    } else {
      warm();
    }
    setSlow(false);
    setProblem(undefined);
    setStart(next);
  };
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (handing) return;
    const input = event.currentTarget.elements.namedItem('email') as HTMLInputElement;
    const found = emailProblem(input);
    if (found) {
      setProblem(found);
      setStart(undefined);
      input.focus();
      return;
    }
    press({ emailAddress: input.value.trim() });
  };
  const google = () => { if (!handing) press({ google: true }); };
  const edited = () => {
    setProblem(undefined);
    if (notLoaded) setStart(undefined);
  };

  const opening = handing && start.google === true;
  const continuing = handing && !start.google;
  const googleLabel = opening ? signInMessages.openingGoogle : notLoaded && start.google ? signInMessages.tryGoogleAgain : signInMessages.continueWithGoogle;
  const submitLabel = continuing ? signInMessages.continuing : notLoaded && !start.google ? messages.tryAgain : signInMessages.continue;

  return <>
    {!revealed && <form className="signin-start" noValidate onPointerDown={warm} onFocus={warm} onKeyDown={warm} onSubmit={submit}>
      <div className="signin-start-card">
        <button type="button" aria-busy={opening || undefined} aria-disabled={handing || undefined} onClick={google}><GoogleMark />{googleLabel}</button>
        <div className="signin-start-or">{signInMessages.or}</div>
        <label htmlFor="signin-email">{signInMessages.emailAddress}</label>
        <input id="signin-email" name="email" type="email" autoComplete="email" inputMode="email" placeholder={signInMessages.emailPlaceholder} readOnly={handing}
          aria-invalid={problem !== undefined || undefined} aria-describedby="signin-email-error" onChange={edited} />
        <p className="signin-start-error" id="signin-email-error" aria-live="assertive" aria-atomic="true">{problem && (problem === 'missing' ? signInMessages.emailMissing : signInMessages.emailInvalid)}</p>
        <button type="submit" className="primary-action" aria-busy={continuing || undefined} aria-disabled={handing || undefined}>{submitLabel}</button>
      </div>
      <div className="signin-start-foot">
        <span className="sr-only" aria-live="polite">{continuing ? signInMessages.continuing : opening ? signInMessages.openingGoogle : ''}</span>
        {notLoaded ? <p role="alert" className="error-copy">{signInMessages.signInNotLoaded}</p>
          : <span aria-live="polite">{handing && slow ? signInMessages.stillWorking : signInMessages.securedByClerk}</span>}
      </div>
    </form>}
    {Clerk && !retrying && <div ref={clerkBox} className="signin-start-clerk" hidden={!revealed} {...(revealed ? { tabIndex: -1, role: 'group', 'aria-label': signInMessages.signInGroup } : {})}>
      <Clerk key={attempt} {...props} start={start} onReady={onReady} onReveal={onReveal} onFailed={onFailed} />
    </div>}
  </>;
}
