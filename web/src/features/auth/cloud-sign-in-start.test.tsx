import { act, fireEvent, render, screen } from '@testing-library/react';
import { useEffect, useState } from 'react';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { NotAnAgentError } from '../../api/cloud-signup';
import { CloudSignInStart } from './cloud-sign-in-start';
import { signupMessages } from './signup-messages';

// Clerk is a stand-in drawn in the shape ClerkSession reads: its first step (.cl-signIn-start) with a Google
// button, the email field and Continue. `draw` holds the form back, `step` moves it past the first step.
const clerk = vi.hoisted(() => ({
  loaded: true, signedIn: false, status: 'ready', draw: true, buttonDisabled: false, buttonMissing: false,
  leaveStartOnPress: false, after: 'text' as 'text' | 'code', invalidField: false, ignoreEmail: false, getToken: vi.fn(), signOut: vi.fn(), providers: vi.fn(), pressed: vi.fn(),
  redraw: undefined as (() => void) | undefined, chunkLoads: 0,
  // The real library keeps one Clerk per page, dropped only when its provider leaves; `instances` counts them.
  instance: undefined as number | undefined, instances: 0, changed: undefined as (() => void) | undefined,
}));

vi.mock('./cloud-sign-in', async (importOriginal) => {
  clerk.chunkLoads += 1;
  return await importOriginal();
});

vi.mock('@clerk/clerk-react', () => ({
  ClerkProvider: function FakeProvider({ children }: { children: React.ReactNode }) {
    const [instance] = useState(() => (clerk.instance ??= ++clerk.instances));
    useEffect(() => { clerk.providers(instance); return () => { clerk.instance = undefined; }; }, [instance]);
    return children;
  },
  SignIn: function FakeSignIn({ initialValues }: { initialValues?: { emailAddress?: string } }) {
    const [, setTick] = useState(0);
    const [left, setLeft] = useState(false);
    useEffect(() => { clerk.redraw = () => setTick((tick) => tick + 1); });
    if (!clerk.draw) return null;
    if (left) return clerk.after === 'code' ? <input aria-label="Code" className="cl-otpCodeFieldInput" /> : <p>Check your email</p>;
    return <div className="cl-signIn-start">
      <button type="button" className="cl-socialButtonsBlockButton cl-socialButtonsBlockButton__google" onClick={() => clerk.pressed('google')}>Clerk Google</button>
      <input aria-label="Clerk email" className="cl-formFieldInput" aria-invalid={clerk.invalidField} defaultValue={clerk.ignoreEmail ? '' : initialValues?.emailAddress ?? ''} />
      {!clerk.buttonMissing && <button type="button" className="cl-formButtonPrimary" disabled={clerk.buttonDisabled} onClick={(event) => {
        clerk.pressed(event.currentTarget.parentElement!.querySelector('input')!.value);
        if (clerk.leaveStartOnPress) setLeft(true);
      }}>Clerk Continue</button>}
    </div>;
  },
  useAuth: function useFakeAuth() {
    const [, setTick] = useState(0);
    useEffect(() => { clerk.changed = () => setTick((tick) => tick + 1); }, []);
    return { getToken: clerk.getToken, isLoaded: clerk.loaded, isSignedIn: clerk.signedIn };
  },
  useClerk: () => ({ signOut: clerk.signOut, status: clerk.status }),
}));

const props = { publishableKey: 'pk_test_example', onSessionToken: vi.fn(() => Promise.resolve()), anotherEmail: false, quick: true };
const view = (over: Partial<Parameters<typeof CloudSignInStart>[0]> = {}) => render(<CloudSignInStart {...props} {...over} />);
const email = () => screen.getByRole('textbox', { name: 'Email address' });
const focusEmail = () => fireEvent.focus(email());
// The line under the field. Not an alert: it is always in the page, and an empty alert is one more to every reader of roles.
const emailError = () => document.getElementById('signin-email-error')!;
const submitEmail = async (value: string) => {
  fireEvent.change(email(), { target: { value } });
  fireEvent.submit(email().closest('form')!);
  await settle();
};
// Lets the chunk arrive and React draw, without moving the clock past a wait under test.
const settle = async (ms = 0) => {
  await act(async () => { await vi.dynamicImportSettled(); });
  await act(async () => { await vi.advanceTimersByTimeAsync(ms); });
};
// Clerk's form where no form of the page stands in front of it: React holds its placeholder for 300 ms.
const settleDirect = () => settle(400);
const redraw = async () => { await act(async () => { clerk.redraw?.(); }); await settle(); };

beforeEach(() => {
  vi.useFakeTimers();
  vi.clearAllMocks();
  Object.assign(clerk, { loaded: true, signedIn: false, status: 'ready', draw: true, buttonDisabled: false, buttonMissing: false, leaveStartOnPress: false, after: 'text', invalidField: false, ignoreEmail: false, redraw: undefined, instance: undefined, instances: 0, changed: undefined });
  window.history.replaceState({}, '', '/sign-in');
});
afterEach(() => { vi.useRealTimers(); document.cookie = '__client_uat=; max-age=0'; });

test('nothing of Clerk loads before the form is touched', async () => {
  view();
  await settle(30_000);
  expect(screen.getByRole('button', { name: 'Continue with Google' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Continue' })).toBeInTheDocument();
  expect(email()).not.toHaveFocus();
  expect(clerk.chunkLoads).toBe(0);
  expect(clerk.providers).not.toHaveBeenCalled();
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  expect(emailError()).toBeEmptyDOMElement();
  expect(emailError()).toHaveAttribute('aria-live', 'assertive');
  expect(emailError()).toHaveAttribute('aria-atomic', 'true');
});

test('the first focus loads Clerk once', async () => {
  view();
  focusEmail();
  fireEvent.keyDown(email(), { key: 'a' });
  fireEvent.pointerDown(email());
  await settle();
  expect(clerk.chunkLoads).toBe(1);
  expect(clerk.providers).toHaveBeenCalledTimes(1);
  // Still the page's own form; Clerk waits out of sight.
  expect(screen.getByRole('button', { name: 'Continue' })).toBeInTheDocument();
  expect(screen.getByText('Clerk Continue')).not.toBeVisible();
});

test('Continue hands the typed email to Clerk and presses its button once', async () => {
  view();
  focusEmail();
  await settle();
  await submitEmail('  linh@northwind.help ');
  await settle(500);
  expect(clerk.pressed).toHaveBeenCalledTimes(1);
  expect(clerk.pressed).toHaveBeenCalledWith('linh@northwind.help');
  expect(screen.getByRole('button', { name: 'Continuing…' })).toHaveAttribute('aria-busy', 'true');
  expect(screen.getByRole('button', { name: 'Continuing…' })).toHaveAttribute('aria-disabled', 'true');
  expect(screen.getByRole('button', { name: 'Continuing…' })).toBeEnabled();
  expect(screen.getByRole('button', { name: 'Continue with Google' })).toHaveAttribute('aria-disabled', 'true');
  expect(email()).toHaveAttribute('readonly');
  // A second press is ignored.
  fireEvent.submit(email().closest('form')!);
  fireEvent.click(screen.getByRole('button', { name: 'Continue with Google' }));
  await settle(5_000);
  expect(clerk.pressed).toHaveBeenCalledTimes(1);
});

test('Google presses Clerk\'s Google button', async () => {
  view();
  fireEvent.click(screen.getByRole('button', { name: 'Continue with Google' }));
  await settle(500);
  expect(clerk.pressed).toHaveBeenCalledTimes(1);
  expect(clerk.pressed).toHaveBeenCalledWith('google');
  expect(screen.getByRole('button', { name: 'Opening Google…' })).toHaveAttribute('aria-busy', 'true');
  expect(screen.getByRole('button', { name: 'Continue' })).toHaveAttribute('aria-disabled', 'true');
  // The page has not left two seconds later: Clerk's own form is shown, so nothing stays hidden.
  await settle(2_000);
  expect(screen.getByText('Clerk Google')).toBeVisible();
  expect(screen.queryByRole('button', { name: 'Opening Google…' })).not.toBeInTheDocument();
});

test('when Clerk\'s button cannot be pressed its own form shows with the email filled in', async () => {
  clerk.buttonMissing = true;
  view();
  await submitEmail('linh@northwind.help');
  await settle(4_800);
  expect(screen.getByLabelText('Clerk email')).not.toBeVisible();
  await settle(400);
  expect(screen.getByLabelText('Clerk email')).toBeVisible();
  expect(screen.getByLabelText('Clerk email')).toHaveValue('linh@northwind.help');
  expect(screen.queryByRole('textbox', { name: 'Email address' })).not.toBeInTheDocument();
  expect(clerk.pressed).not.toHaveBeenCalled();
});

test('a live Clerk session loads Clerk at once', async () => {
  document.cookie = '__client_uat=1766600000';
  view();
  await settleDirect();
  expect(clerk.providers).toHaveBeenCalledTimes(1);
  expect(screen.queryByRole('textbox', { name: 'Email address' })).not.toBeInTheDocument();
  expect(screen.getByText('Clerk Continue')).toBeVisible();
});

test('coming back from Google loads Clerk at once', async () => {
  window.history.replaceState({}, '', '/sign-in#/sso-callback');
  view();
  await settleDirect();
  expect(clerk.providers).toHaveBeenCalledTimes(1);
  expect(screen.queryByRole('textbox', { name: 'Email address' })).not.toBeInTheDocument();
});

test('a workspace chosen ahead and "Use another email" load Clerk at once', async () => {
  for (const over of [{ workspace: 'acme' }, { anotherEmail: true }]) {
    const { unmount } = view(over);
    await settleDirect();
    expect(screen.queryByRole('textbox', { name: 'Email address' })).not.toBeInTheDocument();
    expect(screen.getByText('Clerk Continue')).toBeVisible();
    unmount();
  }
});

// Clerk's own hash routing moves the address once its form is used; the page must not then throw Clerk away.
test('the choice to wait for a touch is made once', async () => {
  const { rerender } = view();
  focusEmail();
  await settle();
  window.history.replaceState({}, '', '/sign-in#/factor-one');
  document.cookie = '__client_uat=1766600000';
  rerender(<CloudSignInStart {...props} />);
  await settle();
  expect(clerk.providers).toHaveBeenCalledTimes(1);
});

test('a server without billing keeps Clerk\'s own form', async () => {
  view({ quick: false });
  await settleDirect();
  expect(screen.queryByRole('textbox', { name: 'Email address' })).not.toBeInTheDocument();
  expect(screen.getByText('Clerk Continue')).toBeVisible();
  expect(clerk.providers).toHaveBeenCalledTimes(1);
});

test.each([
  ['', 'Enter your work email.'],
  ['   ', 'Enter your work email.'],
  ['linh', 'Use a full address, like you@company.com.'],
  ['linh@northwind', 'Use a full address, like you@company.com.'],
])('an invalid email never reaches Clerk (%j)', async (value, words) => {
  view();
  await submitEmail(value);
  await settle(6_000);
  expect(clerk.pressed).not.toHaveBeenCalled();
  expect(emailError()).toHaveTextContent(words);
  expect(email()).toHaveAttribute('aria-invalid', 'true');
  expect(email()).toHaveAccessibleDescription(words);
  expect(email()).toHaveFocus();
  expect(screen.getByRole('button', { name: 'Continue' })).not.toHaveAttribute('aria-disabled');
  // Typing again takes the words away.
  fireEvent.change(email(), { target: { value: 'linh@northwind.help' } });
  expect(emailError()).toBeEmptyDOMElement();
  expect(email()).not.toHaveAttribute('aria-invalid');
});

test('a Clerk error after the hand-over is visible', async () => {
  view();
  await submitEmail('linh@northwind.help');
  await settle(500);
  // Clerk stays on its first step, where it says what is wrong with the email.
  expect(screen.getByText('Clerk Continue')).not.toBeVisible();
  await settle(2_000);
  expect(screen.getByText('Clerk Continue')).toBeVisible();
  expect(screen.queryByRole('textbox', { name: 'Email address' })).not.toBeInTheDocument();
});

test('a sign-up check after the hand-over is visible', async () => {
  clerk.leaveStartOnPress = true;
  view();
  await submitEmail('new@northwind.help');
  await settle(500);
  // Shown as soon as Clerk leaves its first step, not after the two seconds.
  expect(screen.getByText('Check your email')).toBeVisible();
  expect(screen.queryByRole('textbox', { name: 'Email address' })).not.toBeInTheDocument();
});

// The real Clerk asks some browsers to solve its check before it asks for the code. Its form has the person then:
// drawing it again would lose the sign-up, and hiding it would leave nothing to type the code into.
test('the code field that follows the check stands in the same form, still shown', async () => {
  clerk.leaveStartOnPress = true;
  view();
  await submitEmail('new@northwind.help');
  await settle(500);
  const check = screen.getByText('Check your email');
  const shown = check.closest('.signin-start-clerk');
  clerk.after = 'code';
  await redraw();
  await settle(30_000);
  expect(screen.getByLabelText('Code')).toBeVisible();
  expect(screen.getByLabelText('Code').closest('.signin-start-clerk')).toBe(shown);
  expect(screen.queryByText('Clerk Continue')).not.toBeInTheDocument();
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  expect(clerk.providers).toHaveBeenCalledTimes(1);
  expect(clerk.pressed).toHaveBeenCalledTimes(1);
});

test('the button wait starts when Clerk has drawn its form', async () => {
  clerk.loaded = false;
  clerk.draw = false;
  clerk.buttonMissing = true;
  const { rerender } = view();
  await submitEmail('linh@northwind.help');
  await settle(10_000);
  // Clerk is still downloading: no deadline runs, the email is kept.
  expect(email()).toHaveValue('linh@northwind.help');
  expect(screen.getByRole('button', { name: 'Continuing…' })).toHaveAttribute('aria-busy', 'true');
  clerk.loaded = true;
  clerk.draw = true;
  rerender(<CloudSignInStart {...props} />);
  await redraw();
  await settle(4_800);
  expect(screen.getByRole('textbox', { name: 'Email address' })).toBeInTheDocument();
  await settle(400);
  expect(screen.queryByRole('textbox', { name: 'Email address' })).not.toBeInTheDocument();
});

test('the press waits for the form mounted with the email', async () => {
  view();
  focusEmail();
  await settle();
  // The form mounted for the typed email is not drawn yet: nothing is pressed.
  clerk.draw = false;
  await submitEmail('linh@northwind.help');
  await settle(1_000);
  expect(clerk.pressed).not.toHaveBeenCalled();
  // Drawn with its button still busy: still nothing.
  clerk.draw = true;
  clerk.buttonDisabled = true;
  await redraw();
  await settle(1_000);
  expect(clerk.pressed).not.toHaveBeenCalled();
  clerk.buttonDisabled = false;
  await redraw();
  await settle(200);
  expect(clerk.pressed).toHaveBeenCalledTimes(1);
  expect(clerk.pressed).toHaveBeenCalledWith('linh@northwind.help');
});

const failure = 'Sign-in could not load. Check your connection or ad blocker, then try again.';
const failed = () => screen.queryByText(failure);
// The stand-in reads these on its next render.
const redrawWith = async (rerender: (ui: React.ReactElement) => void, next: Partial<typeof clerk>) => {
  Object.assign(clerk, next);
  rerender(<CloudSignInStart {...props} />);
  await settle();
};

test('when Clerk cannot load it says so and keeps the email; one press tries again and goes on', async () => {
  clerk.loaded = false;
  clerk.draw = false;
  const { rerender } = view();
  await submitEmail('linh@northwind.help');
  await redrawWith(rerender, { status: 'error' });
  expect(failed()).toHaveAttribute('role', 'alert');
  expect(email()).toHaveValue('linh@northwind.help');

  Object.assign(clerk, { status: 'ready', loaded: true, draw: true });
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  await settle(200);
  expect(clerk.providers).toHaveBeenCalledTimes(2);
  // A new Clerk: the one that failed stays failed.
  expect(clerk.providers).toHaveBeenLastCalledWith(2);
  expect(failed()).not.toBeInTheDocument();
  expect(clerk.pressed).toHaveBeenCalledTimes(1);
  expect(clerk.pressed).toHaveBeenCalledWith('linh@northwind.help');
});

test('a failed Google press offers to try Google again, and editing the email puts the form back', async () => {
  clerk.loaded = false;
  clerk.draw = false;
  const { rerender } = view();
  fireEvent.click(screen.getByRole('button', { name: 'Continue with Google' }));
  await settle();
  await redrawWith(rerender, { status: 'error' });
  expect(screen.getByRole('button', { name: 'Try Google again' })).not.toHaveAttribute('aria-disabled');
  expect(screen.getByRole('button', { name: 'Continue' })).not.toHaveAttribute('aria-disabled');
  fireEvent.change(email(), { target: { value: 'l' } });
  expect(screen.getByRole('button', { name: 'Continue with Google' })).toBeInTheDocument();
  expect(failed()).not.toBeInTheDocument();
});

test('a failure before any press is silent, and the next press loads Clerk anew', async () => {
  clerk.loaded = false;
  clerk.draw = false;
  const { rerender } = view();
  focusEmail();
  await settle();
  await redrawWith(rerender, { status: 'error' });
  await settle(30_000);
  expect(failed()).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Continue' })).toBeInTheDocument();
  Object.assign(clerk, { status: 'ready', loaded: true, draw: true });
  await submitEmail('linh@northwind.help');
  await settle(200);
  expect(clerk.providers).toHaveBeenCalledTimes(2);
  expect(clerk.pressed).toHaveBeenCalledWith('linh@northwind.help');
});

test('a wait over 5 seconds says so, and over 15 says sign-in could not load; a late Clerk still goes on', async () => {
  clerk.loaded = false;
  clerk.draw = false;
  const { rerender } = view();
  await submitEmail('linh@northwind.help');
  await settle(4_800);
  expect(screen.getByText('Secured by Clerk')).toBeInTheDocument();
  await settle(400);
  expect(screen.getByText('Still working. This can take a few more seconds.')).toBeInTheDocument();
  await settle(9_600);
  expect(failed()).not.toBeInTheDocument();
  await settle(400);
  expect(failed()).toBeInTheDocument();
  await redrawWith(rerender, { loaded: true, draw: true });
  await redraw();
  await settle(200);
  expect(clerk.pressed).toHaveBeenCalledWith('linh@northwind.help');
  // It is going on, so nothing asks the person to press again.
  expect(failed()).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Try again' })).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Continuing…' })).toHaveAttribute('aria-disabled', 'true');
});

// The email was for one sign-in. "Use another account" is asked for to type a different one.
test('another account starts from an empty email and is not pressed for', async () => {
  clerk.leaveStartOnPress = true;
  clerk.getToken.mockResolvedValue('token');
  clerk.signOut.mockImplementation(async () => { clerk.signedIn = false; clerk.changed?.(); });
  view({ onSessionToken: vi.fn(() => Promise.reject(new NotAnAgentError())) });
  await submitEmail('stranger@northwind.help');
  await settle(500);
  await act(async () => { clerk.signedIn = true; clerk.changed?.(); });
  await settle(500);
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: signupMessages.useAnotherAccount })); });
  await settle(3_000);
  expect(screen.getByLabelText('Clerk email')).toBeVisible();
  expect(screen.getByLabelText('Clerk email')).toHaveValue('');
  expect(clerk.pressed).toHaveBeenCalledTimes(1);
});

// A session the page is ending (signed out, but its cookie could not be read) is not a sign-in with the typed email.
test('ending an old session keeps the typed email and still presses for it', async () => {
  clerk.signedIn = true;
  clerk.signOut.mockImplementation(async () => { clerk.signedIn = false; clerk.changed?.(); });
  view({ endSession: true });
  await submitEmail('linh@northwind.help');
  await settle(6_000);
  expect(clerk.signOut).toHaveBeenCalledTimes(1);
  expect(clerk.pressed).toHaveBeenCalledTimes(1);
  expect(clerk.pressed).toHaveBeenCalledWith('linh@northwind.help');
});

test('after the hand-over the focus goes to the code field', async () => {
  clerk.leaveStartOnPress = true;
  clerk.after = 'code';
  view();
  email().focus();
  await submitEmail('linh@northwind.help');
  await settle(500);
  expect(screen.getByRole('textbox', { name: 'Code' })).toHaveFocus();
});

test('after the hand-over the focus goes to the field Clerk refuses', async () => {
  clerk.invalidField = true;
  view();
  email().focus();
  await submitEmail('linh@northwind.help');
  await settle(2_500);
  expect(screen.getByRole('textbox', { name: 'Clerk email' })).toHaveFocus();
});

test('when Clerk\'s button could not be pressed the focus goes to it, never to the email of its first step', async () => {
  // The field does not hold the email, so nothing is pressed for the person.
  clerk.ignoreEmail = true;
  view();
  email().focus();
  await submitEmail('linh@northwind.help');
  await settle(5_200);
  expect(clerk.pressed).not.toHaveBeenCalled();
  expect(screen.getByRole('button', { name: 'Clerk Continue' })).toHaveFocus();
});

test('a form still on its first step with nothing wrong takes the focus as a whole', async () => {
  view();
  email().focus();
  await submitEmail('linh@northwind.help');
  await settle(2_500);
  expect(screen.getByRole('group', { name: 'Sign in' })).toHaveFocus();
});

test('a session Clerk finds after the form is touched is shown', async () => {
  clerk.signedIn = true;
  clerk.getToken.mockImplementation(() => new Promise(() => undefined));
  view();
  focusEmail();
  await settle();
  expect(screen.getByText('Signing in…')).toBeVisible();
  expect(screen.queryByRole('textbox', { name: 'Email address' })).not.toBeInTheDocument();
});

test('Clerk loads once from the first focus to the hand-over', async () => {
  view();
  focusEmail();
  await settle();
  await submitEmail('linh@northwind.help');
  await settle(3_000);
  expect(clerk.providers).toHaveBeenCalledTimes(1);
});

test('a chunk that cannot be downloaded is said after a press; Try again then loads the page anew', async () => {
  vi.resetModules();
  vi.doMock('./cloud-sign-in', () => { throw new Error('Failed to fetch dynamically imported module'); });
  const { CloudSignInStart: Fresh } = await import('./cloud-sign-in-start');
  // The same fresh module registry as the component's: the reload it calls is this one.
  const { navigation } = await import('../../lib/stale-build');
  const reload = vi.spyOn(navigation, 'reload').mockImplementation(() => undefined);
  render(<Fresh {...props} />);
  focusEmail();
  await settle();
  expect(failed()).not.toBeInTheDocument();
  await submitEmail('linh@northwind.help');
  await settle();
  expect(failed()).toBeInTheDocument();
  expect(reload).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(reload).toHaveBeenCalledTimes(1);
  vi.doUnmock('./cloud-sign-in');
  reload.mockRestore();
});
