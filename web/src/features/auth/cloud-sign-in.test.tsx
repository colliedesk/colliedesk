import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, expect, test, vi } from 'vitest';
import { NotAnAgentError } from '../../api/cloud-signup';
import { clerkAppearance, clerkFrontendHost, narrowViewport } from './clerk-appearance';
import { CloudSignIn } from './cloud-sign-in';
import { answerSignupQuestions, giveFirstName } from './test-signup-answers';

const clerk = vi.hoisted(() => ({ getToken: vi.fn(), signOut: vi.fn(), signedIn: true, loaded: true, signInProps: vi.fn(), status: 'ready' }));

vi.mock('@clerk/clerk-react', () => ({
  ClerkProvider: ({ children }: { children: React.ReactNode }) => children,
  SignIn: (props: Record<string, unknown>) => { clerk.signInProps(props); return <div>Clerk widget</div>; },
  useAuth: () => ({ getToken: clerk.getToken, isLoaded: clerk.loaded, isSignedIn: clerk.signedIn }),
  useClerk: () => ({ signOut: clerk.signOut, status: clerk.status }),
}));

beforeEach(() => { vi.clearAllMocks(); clerk.signedIn = true; clerk.loaded = true; clerk.status = 'ready'; });

test('Clerk that failed to start says sign-in could not load, and Try again shows the form once Clerk loads', async () => {
  Object.assign(clerk, { signedIn: false, loaded: false, status: 'error' });
  render(<CloudSignIn publishableKey="pk_test_example" onSessionToken={vi.fn()} />);

  expect(await screen.findByRole('alert')).toHaveTextContent('Sign-in could not load. Check your connection or ad blocker, then try again.');
  expect(screen.queryByText('Clerk widget')).not.toBeInTheDocument();

  Object.assign(clerk, { loaded: true, status: 'ready' });
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(await screen.findByText('Clerk widget')).toBeInTheDocument();
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
});

test('offers a retry when Clerk cannot provide a session token', async () => {
  clerk.getToken.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce('session-token');
  const onSessionToken = vi.fn().mockResolvedValue(undefined);
  render(<CloudSignIn publishableKey="pk_test_example" onSessionToken={onSessionToken} />);

  const retry = await screen.findByRole('button', { name: /try cloud sign-in again/i });
  fireEvent.click(retry);

  await waitFor(() => expect(onSessionToken).toHaveBeenCalledWith('session-token'));
});

test('a verified identity with no workspace can create one, with a token fetched at that moment', async () => {
  clerk.getToken.mockResolvedValueOnce('first-token').mockResolvedValueOnce('fresh-token');
  const onSessionToken = vi.fn().mockRejectedValue(new NotAnAgentError());
  const onSignUp = vi.fn().mockResolvedValue(undefined);
  render(<CloudSignIn publishableKey="pk_test_example" onSessionToken={onSessionToken} onSignUp={onSignUp} />);

  fireEvent.change(await screen.findByLabelText(/workspace name/i), { target: { value: 'Acme Support' } });
  giveFirstName();
  answerSignupQuestions({ goal: 'Pay less per agent', role: 'Support agent', source: 'Search engine' });
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));

  await waitFor(() => expect(onSignUp).toHaveBeenCalledWith('fresh-token', 'Acme Support', { first_name: 'Paul', goal: 'lower_cost', role: 'support_agent', source: 'search' }));
  expect(onSessionToken).toHaveBeenCalledTimes(1);
});

test('without sign-up, an identity with no workspace is told to ask for an invite and can switch account', async () => {
  clerk.getToken.mockResolvedValue('token');
  render(<CloudSignIn publishableKey="pk_test_example" onSessionToken={vi.fn().mockRejectedValue(new NotAnAgentError())} />);

  expect(await screen.findByText(/not part of a workspace yet/i)).toBeInTheDocument();
  expect(screen.queryByLabelText(/workspace name/i)).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Use another account' }));
  expect(clerk.signOut).toHaveBeenCalled();
});

test('"Sign in to your workspace" after a used trial signs the identity out of the sign-up form', async () => {
  clerk.getToken.mockResolvedValue('token');
  const { SignupError } = await import('../../api/cloud-signup');
  render(<CloudSignIn publishableKey="pk_test_example" onSessionToken={vi.fn().mockRejectedValue(new NotAnAgentError())}
    onSignUp={vi.fn().mockRejectedValue(new SignupError('trial_already_used'))} />);
  fireEvent.change(await screen.findByLabelText(/workspace name/i), { target: { value: 'Acme' } });
  giveFirstName();
  answerSignupQuestions();
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Sign in to your workspace' }));
  expect(clerk.signOut).toHaveBeenCalled();
});

test('a failed sign-out is said aloud, not swallowed', async () => {
  clerk.getToken.mockResolvedValue('token');
  clerk.signOut.mockRejectedValue(new Error('offline'));
  render(<CloudSignIn publishableKey="pk_test_example" onSessionToken={vi.fn().mockRejectedValue(new NotAnAgentError())} />);
  fireEvent.click(await screen.findByRole('button', { name: 'Use another account' }));
  expect(await screen.findByText(/sign out failed/i)).toBeInTheDocument();
});

test('keeps Clerk on the current page after sign-in so the exchange still runs', async () => {
  window.history.pushState({}, '', '/sign-in?from=cloud');
  clerk.signedIn = false;
  clerk.getToken.mockResolvedValue('session-token');
  const onSessionToken = vi.fn().mockResolvedValue(undefined);
  const view = render(<CloudSignIn publishableKey="pk_test_example" onSessionToken={onSessionToken} />);

  expect(clerk.signInProps).toHaveBeenLastCalledWith(expect.objectContaining({
    forceRedirectUrl: '/sign-in?from=cloud',
    signUpForceRedirectUrl: '/sign-in?from=cloud',
  }));
  expect(onSessionToken).not.toHaveBeenCalled();

  clerk.signedIn = true;
  view.rerender(<CloudSignIn publishableKey="pk_test_example" onSessionToken={onSessionToken} />);
  await waitFor(() => expect(onSessionToken).toHaveBeenCalledWith('session-token'));
});

// An invited agent has no Clerk identity yet, so Clerk's combined sign-in-or-up flow must be on even
// where Colliedesk sign-up is off; the server still admits only emails that belong to an agent.
test('renders the combined sign-in-or-up flow with and without Colliedesk sign-up', () => {
  clerk.signedIn = false;
  const { unmount } = render(<CloudSignIn publishableKey="pk_test_example" onSessionToken={vi.fn()} />);
  expect(clerk.signInProps).toHaveBeenLastCalledWith(expect.objectContaining({ withSignUp: true }));
  unmount();
  render(<CloudSignIn publishableKey="pk_test_example" onSessionToken={vi.fn()} onSignUp={vi.fn()} />);
  expect(clerk.signInProps).toHaveBeenLastCalledWith(expect.objectContaining({ withSignUp: true }));
});

// Arriving right after a Colliedesk sign-out, an identity session still open in this browser is ended
// first; otherwise the page would exchange it and sign the same person straight back in.
test('arriving signed out ends the open identity session before anything is exchanged, then shows the form', async () => {
  clerk.signOut.mockImplementation(() => { clerk.signedIn = false; return Promise.resolve(); });
  const onSessionToken = vi.fn().mockResolvedValue(undefined);
  render(<CloudSignIn publishableKey="pk_test_example" endSession onSessionToken={onSessionToken} />);

  await waitFor(() => expect(clerk.signOut).toHaveBeenCalledTimes(1));
  expect(await screen.findByText('Clerk widget')).toBeInTheDocument();
  expect(clerk.getToken).not.toHaveBeenCalled();
  expect(onSessionToken).not.toHaveBeenCalled();
});

test('a sign-in completed after arriving signed out is exchanged, not signed out again', async () => {
  clerk.signedIn = false;
  clerk.getToken.mockResolvedValue('fresh-token');
  const onSessionToken = vi.fn().mockResolvedValue(undefined);
  const view = render(<CloudSignIn publishableKey="pk_test_example" endSession onSessionToken={onSessionToken} />);
  expect(await screen.findByText('Clerk widget')).toBeInTheDocument();

  clerk.signedIn = true;
  view.rerender(<CloudSignIn publishableKey="pk_test_example" endSession onSessionToken={onSessionToken} />);
  await waitFor(() => expect(onSessionToken).toHaveBeenCalledWith('fresh-token'));
  expect(clerk.signOut).not.toHaveBeenCalled();
});

test('the form returns to the sign-in page without the signed-out marker, so finishing sign-in never signs out again', () => {
  window.history.pushState({}, '', '/sign-in?signed_out=true&buy=founding');
  clerk.signedIn = false;
  render(<CloudSignIn publishableKey="pk_test_example" endSession onSessionToken={vi.fn()} />);
  expect(clerk.signInProps).toHaveBeenLastCalledWith(expect.objectContaining({
    forceRedirectUrl: '/sign-in?buy=founding',
    signUpForceRedirectUrl: '/sign-in?buy=founding',
  }));
});

test('an identity sign-out that fails is said aloud, nothing is exchanged, and it can be tried again', async () => {
  clerk.signOut.mockRejectedValueOnce(new Error('offline')).mockImplementationOnce(() => { clerk.signedIn = false; return Promise.resolve(); });
  const onSessionToken = vi.fn();
  render(<CloudSignIn publishableKey="pk_test_example" endSession onSessionToken={onSessionToken} />);

  expect(await screen.findByText(/sign out failed/i)).toBeInTheDocument();
  expect(onSessionToken).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(await screen.findByText('Clerk widget')).toBeInTheDocument();
  expect(onSessionToken).not.toHaveBeenCalled();
});

// Clerk titles its first step with its own h1 ("Continue to Colliedesk"); the page already has one,
// so that header is hidden. Later steps keep theirs: it carries "Check your email" and the address.
// The card fills the panel instead of Clerk's fixed width, so a 390 px screen does not scroll sideways.
test('the Clerk form drops its own first-step header and fits the panel width', () => {
  clerk.signedIn = false;
  render(<CloudSignIn publishableKey="pk_test_example" onSessionToken={vi.fn()} />);
  const { appearance } = clerk.signInProps.mock.lastCall![0] as { appearance: { elements: Record<string, Record<string, unknown>> } };
  expect(appearance.elements.card).toMatchObject({ '&.cl-signIn-start .cl-header': { display: 'none' } });
  expect(appearance.elements.rootBox).toMatchObject({ width: '100%' });
  expect(appearance.elements.cardBox).toMatchObject({ width: '100%', maxWidth: '100%' });
});

test('on a touch screen or a window 480 px wide or less, the sign-in form\'s buttons and fields are 44 px tall, and its field text 16 px', () => {
	const elements = clerkAppearance().elements as Record<string, Record<string, unknown>>;
	expect(narrowViewport).toBe('@media (pointer: coarse), (max-width: 30rem)');
	expect(elements.formFieldInput?.[narrowViewport]).toEqual(expect.objectContaining({ fontSize: '16px' }));
	for (const element of ['formButtonPrimary', 'socialButtonsBlockButton', 'formFieldInput', 'otpCodeFieldInput']) {
		expect(elements[element]?.[narrowViewport], element).toEqual(expect.objectContaining({ minHeight: '44px' }));
	}
});

test('the Clerk host to warm up is read from the publishable key, and a malformed key gives none', () => {
	// pk_live_ + base64("clerk.colliedesk.com$"), as Clerk issues it.
	expect(clerkFrontendHost('pk_live_Y2xlcmsuY29sbGllZGVzay5jb20k')).toBe('clerk.colliedesk.com');
	expect(clerkFrontendHost('pk_test_not-base64!')).toBeUndefined();
	expect(clerkFrontendHost('')).toBeUndefined();
});

// Clerk's script, then its form, arrive after the page: until the form is drawn, grey blocks in its shape
// hold the panel, so nothing jumps when it comes and a person sees where the form will be.
test('while Clerk loads, grey blocks in the shape of its form hold the panel and the wait is named for screen readers', () => {
  clerk.loaded = false;
  clerk.signedIn = false;
  const { container } = render(<CloudSignIn publishableKey="pk_test_example" onSessionToken={vi.fn()} />);
  expect(screen.getByRole('status')).toHaveTextContent('Loading sign in…');
  expect(screen.getByRole('status')).toHaveClass('sr-only');
  expect(container.querySelector('[aria-hidden="true"] .signin-skeleton')).not.toBeNull();
  expect(screen.queryByText('Clerk widget')).not.toBeInTheDocument();
});

test('once Clerk has loaded, the blocks stay until its form is drawn, then give way to it', async () => {
  clerk.signedIn = false;
  render(<CloudSignIn publishableKey="pk_test_example" onSessionToken={vi.fn()} />);
  expect(screen.getByText('Clerk widget')).not.toBeVisible();
  expect(screen.getByRole('status')).toHaveTextContent('Loading sign in…');

  const button = document.createElement('button');
  button.className = 'cl-formButtonPrimary';
  act(() => { screen.getByText('Clerk widget').append(button); });

  await waitFor(() => expect(screen.getByText('Clerk widget')).toBeVisible());
  expect(screen.queryByRole('status')).not.toBeInTheDocument();
});
