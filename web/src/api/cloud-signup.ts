import { browserTimeZone } from '../lib/format-date';
import { clearSignupAttribution, readSignupAttribution } from '../lib/signup-attribution';
import { errorCode } from './client';
import type { RequestBody } from './client';
import { cloudWorkspaceChoicesSchema, redeemedSchema } from './schemas';
import type { CloudWorkspaceChoices, Generated } from './schemas';

// SignupAnswers are what the sign-up form asks about the team; the server stores them with the workspace.
// A visitor who came with a plan in mind may give some, or none (the server takes each answer on its own).
export interface SignupAnswers {
  goal: Generated<'OnboardingGoal'>;
  role: Generated<'OnboardingRole'>;
  source: Generated<'OnboardingSource'>;
  // The person's own name: the form always sends a first name.
  first_name: string;
  last_name: string;
}

// NotAnAgentError means the identity provider vouched for the email but no workspace has that
// person as an agent (HTTP 403 `forbidden` from the cloud exchange): the place to offer sign-up.
export class NotAnAgentError extends Error {
  constructor() {
    super('This email is not an agent of any workspace');
    this.name = 'NotAnAgentError';
  }
}

// CloudWorkspaceChoiceError carries the verified email's workspaces when it has more than one and none was named, or
// one and the person came to start a trial they can still have.
export class CloudWorkspaceChoiceError extends Error {
  readonly choices: CloudWorkspaceChoices;

  constructor(choices: CloudWorkspaceChoices) {
    super('Choose a workspace');
    this.choices = choices;
  }
}

// exchangeCloudSession signs the verified identity of the bearer token in to its workspace.
export async function exchangeCloudSession(token: string, workspaceSlug?: string, next?: string, startTrial?: true) {
  // The user agent names this device in Settings → Sessions, as it does for a pairing link.
  // The browser's timezone starts a first-time agent on their own clock instead of UTC.
  const body: RequestBody<'exchangeCloudSession'> = { label: navigator.userAgent, workspace_slug: workspaceSlug || undefined, timezone: browserTimeZone(), next: next || undefined, start_trial: startTrial };
  const response = await fetch('/api/v1/auth/cloud/exchange', {
    method: 'POST', credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
    body: JSON.stringify(body),
  });
  if (response.status === 409) {
    throw new CloudWorkspaceChoiceError(cloudWorkspaceChoicesSchema.parse(await response.json()));
  }
  if (response.status === 403 && (await errorCode(response)) === 'forbidden') throw new NotAnAgentError();
  if (!response.ok) throw new Error(`API ${response.status}`);
  return redeemedSchema.parse(await response.json());
}

export type SignupReason = 'trial_already_used' | 'rate_limited' | 'name_not_allowed' | 'slug_unavailable' | 'invalid' | 'invalid_person_name' | 'signup_unavailable' | 'unavailable';

// SignupError carries why a sign-up was refused; the screen picks its own words per reason.
export class SignupError extends Error {
  readonly reason: SignupReason;

  constructor(reason: SignupReason, message = '') {
    super(message || `sign-up refused: ${reason}`);
    this.name = 'SignupError';
    this.reason = reason;
  }
}

async function signupFailure(response: Response): Promise<SignupError> {
  let code = '';
  let message = '';
  try {
    const body = await response.json() as { error?: { code?: unknown; message?: unknown } };
    if (typeof body.error?.code === 'string') code = body.error.code;
    if (typeof body.error?.message === 'string') message = body.error.message;
  } catch {
    // An unreadable body is mapped from the status alone.
  }
  if (response.status === 409 && code === 'trial_already_used') return new SignupError('trial_already_used', message);
  if (response.status === 409) return new SignupError('slug_unavailable', message);
  if (response.status === 422) return new SignupError('name_not_allowed', message);
  if (response.status === 429) return new SignupError('rate_limited', message);
  if (response.status === 503) return new SignupError('signup_unavailable', message);
  if (response.status === 400) return new SignupError(/^(first|last)_name /.test(message) ? 'invalid_person_name' : 'invalid', message);
  return new SignupError('unavailable');
}

// signUpCloud creates a trial workspace for the verified identity of the bearer token and returns
// the signed-in agent and workspace (the session cookie is set by the response).
// The post or ad the sign-in link came from goes with it, and is forgotten once the trial exists.
export async function signUpCloud(token: string, workspaceName: string, answers?: Partial<SignupAnswers>, next?: string) {
  const attribution = readSignupAttribution();
  const response = await fetch('/api/v1/auth/cloud/signup', {
    method: 'POST', credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
    body: JSON.stringify({ workspace_name: workspaceName, ...answers, timezone: browserTimeZone(), ...(next ? { next } : {}), ...(attribution ? { attribution } : {}) }),
  });
  if (!response.ok) throw await signupFailure(response);
  const redeemed = redeemedSchema.parse(await response.json());
  clearSignupAttribution();
  return redeemed;
}
