import { createHash } from 'node:crypto';
import type { Page } from '@playwright/test';
import type { IdentityProvider } from './identity-provider';

// fakeClerk puts a stand-in for Clerk's browser library on the page before the app loads, so a journey goes
// through the sign-in page's own form: an email, any code, then the page's own sign-up form. @clerk/clerk-react
// uses a window.Clerk already there instead of downloading clerk-js, so nothing reaches Clerk; the session token
// is signed by the local identity provider for the email typed. Only the test loads it (an init script): the
// app's bundle never carries it. Clerk's real widget is not under test.
export async function fakeClerk(page: Page, provider: IdentityProvider): Promise<void> {
  await page.exposeFunction('__e2eIdentityToken', (email: string) =>
    provider.token({ email, sub: `user_${createHash('sha1').update(email).digest('hex').slice(0, 10)}` }));
  await page.addInitScript(installFakeClerk);
  await keyedForClerk(page);
}

// The host the publishable key of keyedForClerk names: where Clerk's library would download from.
export const clerkHost = 'clerk.e2e.colliedesk.local';

// @clerk/clerk-react refuses a publishable key that names no Frontend API host, and the e2e server's key names
// none (so no other journey ever tries to download Clerk). This page alone gets a key in the shape Clerk checks.
export async function keyedForClerk(page: Page): Promise<void> {
  await page.route('**/api/v1/config', async (route) => {
    const response = await route.fetch();
    const config = await response.json() as { cloud_sign_in: { publishable_key: string | null } };
    config.cloud_sign_in.publishable_key = `pk_test_${Buffer.from(`${clerkHost}$`).toString('base64')}`;
    await route.fulfill({ response, json: config });
  });
}

// Runs in the page, serialized by Playwright: it may use nothing from this module.
function installFakeClerk() {
  type Session = { id: string; status: string; user: unknown; actor: null; factorVerificationAge: null; lastActiveToken: unknown; getToken: () => Promise<string> };
  const w = window as unknown as { Clerk?: unknown; __e2eIdentityToken: (email: string) => Promise<string> };
  if (w.Clerk) return;
  const listeners = new Set<(resources: unknown) => void>();
  const statusListeners = new Set<(status: string) => void>();
  const state: { session: Session | null; user: unknown } = { session: null, user: null };
  const client = () => ({ sessions: state.session ? [state.session] : [], activeSessions: state.session ? [state.session] : [], signIn: {}, signUp: {}, lastActiveSessionId: state.session?.id ?? null });
  const resources = () => ({ client: client(), session: state.session, user: state.user, organization: null });
  const emit = () => listeners.forEach((listener) => listener(resources()));
  // The widget: an email form (Clerk's first step, with its Google button and the email it was mounted with),
  // then a code form; any code signs the email in.
  const render = (node: HTMLElement, props?: { initialValues?: { emailAddress?: string } }) => {
    node.innerHTML = '<div class="cl-signIn-start"><button type="button" class="cl-socialButtonsBlockButton cl-socialButtonsBlockButton__google">Continue with Google</button><form data-step="email"><label>Email address<input class="cl-formFieldInput" name="identifier" type="email"></label><button class="cl-formButtonPrimary" type="submit">Continue</button></form></div>';
    node.querySelector('input')!.value = props?.initialValues?.emailAddress ?? '';
    node.querySelector('form')!.onsubmit = (event) => {
      event.preventDefault();
      const email = node.querySelector('input')!.value.trim();
      if (!email) return;
      node.innerHTML = '<form data-step="code"><label>Verification code<input class="cl-formFieldInput cl-otpCodeFieldInput" name="code" inputmode="numeric" maxlength="6"></label><button class="cl-formButtonPrimary" type="submit">Continue</button></form>';
      node.querySelector('form')!.onsubmit = (sent) => {
        sent.preventDefault();
        state.user = { id: 'user_e2e', primaryEmailAddress: { emailAddress: email }, emailAddresses: [{ emailAddress: email }], organizationMemberships: [] };
        state.session = { id: 'sess_e2e', status: 'active', user: state.user, actor: null, factorVerificationAge: null,
          lastActiveToken: { jwt: { claims: { sub: 'user_e2e', sid: 'sess_e2e', __raw: 'e2e' } } }, getToken: () => w.__e2eIdentityToken(email) };
        emit();
      };
    };
  };
  const clerk = {
    loaded: false, status: 'loading', version: '5.0.0-e2e', telemetry: undefined, organization: null,
    get client() { return client(); },
    get session() { return state.session; },
    get user() { return state.user; },
    get isSignedIn() { return state.session !== null; },
    async load() { clerk.loaded = true; clerk.status = 'ready'; statusListeners.forEach((listener) => listener('ready')); },
    addListener(listener: (resources: unknown) => void) { listeners.add(listener); listener(resources()); return () => listeners.delete(listener); },
    on(event: string, listener: (status: string) => void, options?: { notify?: boolean }) { if (event === 'status') { statusListeners.add(listener); if (options?.notify) listener(clerk.status); } },
    off(_event: string, listener: (status: string) => void) { statusListeners.delete(listener); },
    mountSignIn(node: HTMLElement, props?: { initialValues?: { emailAddress?: string } }) { render(node, props); },
    unmountSignIn(node?: HTMLElement) { if (node) node.innerHTML = ''; },
    mountSignUp(node: HTMLElement, props?: { initialValues?: { emailAddress?: string } }) { render(node, props); },
    unmountSignUp(node?: HTMLElement) { if (node) node.innerHTML = ''; },
    async signOut() { state.session = null; state.user = null; emit(); },
    async setActive() { /* one session only */ },
    __unstable__updateProps() { /* nothing to update */ },
    addOnLoaded(callback: () => void) { callback(); },
  };
  w.Clerk = clerk;
}

// signInByCode goes through the sign-in page: the email on the page's own form (which hands it to the stand-in's
// first step and presses its button), then a code on the stand-in's second step.
export async function signInByCode(page: Page, email: string): Promise<void> {
  await page.getByRole('textbox', { name: 'Email address' }).fill(email);
  await page.getByRole('button', { name: 'Continue', exact: true }).click();
  await page.locator('input[name=code]').fill('424242');
  await page.locator('button.cl-formButtonPrimary').click();
}
