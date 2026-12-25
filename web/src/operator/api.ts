import type { components } from '../api/generated';
import { lazyWords } from './lang';

// The console's client: same-origin fetch with the operator cookie. It never imports the workspace app's
// client, messages or query cache, so the app's first bundle and the console's stay apart.
export type Schemas = components['schemas'];
export type Setting = Schemas['OperatorSetting'];
export type Config = Schemas['OperatorConfig'];
export type Status = Schemas['OperatorStatus'];
export type Me = Schemas['OperatorMe'];
export type Version = Schemas['OperatorConfigVersion'];
export type OperatorRequest = Schemas['OperatorRequest'];
export type AuditEntry = Schemas['OperatorAuditEntry'];
export type Operator = Schemas['Operator'];
export type OperatorSession = Schemas['OperatorSession'];
export type SignInStep = Schemas['OperatorSignInStep'];
export type Guard = Schemas['OperatorConfigGuard'];
export type Trial = Schemas['OperatorTrial'];
export type Product = Schemas['OperatorProduct'];
export type Feature = Schemas['OperatorFeature'];
export type TrialWorkspace = Schemas['OperatorTrialWorkspace'];
export type LifecycleEmail = Schemas['LifecycleEmail'];
export type ActivationReport = Schemas['TrialActivationReport'];

// cloudPublishableKey is the identity provider's key when the server offers cloud sign-in on this console
// (<meta name="colliedesk-operator-clerk">, filled by the server only then); "" otherwise.
export function cloudPublishableKey(): string {
  return document.querySelector('meta[name="colliedesk-operator-clerk"]')?.getAttribute('content') ?? '';
}

export class ApiError extends Error {
  constructor(readonly status: number, readonly code: string, message: string, readonly body: Record<string, unknown> = {}) {
    super(message);
  }
  get fields(): Record<string, string> {
    return ((this.body.fields as Record<string, string> | undefined) ?? {});
  }
}

// sessionEnded is called on any 401 of a signed-in screen, so the shell keeps the form and asks for a new link.
let sessionEnded: () => void = () => {};
export function onSessionEnded(listener: () => void) { sessionEnded = listener; }

let keyCount = 0;
function idempotencyKey() {
  keyCount += 1;
  return `console-${Date.now().toString(36)}-${keyCount}`;
}

export async function call<T>(method: string, path: string, body?: unknown, headers: Record<string, string> = {}, signedIn = true): Promise<T> {
  const init: RequestInit = { method, credentials: 'same-origin', headers: { Accept: 'application/json', ...headers } };
  if (body !== undefined) {
    init.body = JSON.stringify(body);
    (init.headers as Record<string, string>)['Content-Type'] = 'application/json';
  }
  if (method === 'POST' && !headers['Idempotency-Key']) (init.headers as Record<string, string>)['Idempotency-Key'] = idempotencyKey();
  const response = await fetch(path, init);
  const text = await response.text();
  const parsed = text ? JSON.parse(text) as Record<string, unknown> : {};
  lazyWords.coded?.(parsed);
  if (!response.ok) {
    if (response.status === 401 && signedIn) sessionEnded();
    const error = (parsed.error ?? {}) as Record<string, unknown>;
    throw new ApiError(response.status, String(error.code ?? 'error'), String(error.message ?? response.statusText), error);
  }
  return parsed as T;
}

export const api = {
  me: () => call<Me>('GET', '/api/v1/operator/auth/me'),
  status: () => call<Status>('GET', '/api/v1/operator/status'),
  config: () => call<Config>('GET', '/api/v1/operator/config'),
  change: (body: Schemas['OperatorConfigChange']) => call<Schemas['OperatorConfigSaved']>('PATCH', '/api/v1/operator/config', body),
  check: (body: unknown) => call<Schemas['OperatorConfigCheck']>('POST', '/api/v1/operator/config/check', body),
  versions: () => call<{ running_version: number; items: Version[] }>('GET', '/api/v1/operator/config/versions'),
  trial: (action: 'confirm' | 'revert', body: { version: number; reauth_code?: string }) =>
    call<Schemas['OperatorConfigSaved']>('POST', action === 'confirm' ? '/api/v1/operator/config/trial/confirm' : '/api/v1/operator/config/trial/revert', body),
  products: () => call<{ items: Product[] }>('GET', '/api/v1/operator/billing/products'),
  addProduct: (body: { product_id: string; plan: Product['plan']; period: Product['period']; on_sale: boolean; reauth_code?: string }) =>
    call<Product>('POST', '/api/v1/operator/billing/products', body),
  setOnSale: (id: string, body: { on_sale: boolean; reauth_code?: string }) => call<Product>('PATCH', `/api/v1/operator/billing/products/${encodeURIComponent(id)}`, body),
  restore: (id: number, body: { base_version: number; reauth_code?: string; confirm?: Record<string, string> }) => call<Schemas['OperatorConfigSaved']>('POST', `/api/v1/operator/config/versions/${id}/restore`, body),
  audit: (query: string) => call<{ items: AuditEntry[] }>('GET', `/api/v1/operator/audit${query}`),
  requests: () => call<{ items: OperatorRequest[] }>('GET', '/api/v1/operator/requests'),
  decide: (id: string, action: 'approve' | 'reject', body: Record<string, unknown>) =>
    call<{ request: OperatorRequest; result: unknown } | OperatorRequest>('POST',
      action === 'approve' ? `/api/v1/agent-requests/${id}/approve` : `/api/v1/agent-requests/${id}/reject`, body, { 'X-Colliedesk-Realm': 'operator' }),
  team: () => call<{ operators: Operator[]; sessions: OperatorSession[] }>('GET', '/api/v1/operator/operators'),
  invite: (email: string, reauthCode: string) => call<{ email: string; link: string; expires_at: string }>('POST', '/api/v1/operator/operators', { email, reauth_code: reauthCode }),
  revokeOperator: (id: string, reauthCode: string) => call<void>('DELETE', `/api/v1/operator/operators/${id}`, undefined, { 'X-Colliedesk-Reauth': reauthCode }),
  revokeSession: (id: string, reauthCode: string) => call<void>('DELETE', `/api/v1/operator/sessions/${id}`, undefined, { 'X-Colliedesk-Reauth': reauthCode }),
  createToken: (label: string, permissions: string[], reauthCode: string) =>
    call<{ token: string; session: OperatorSession }>('POST', '/api/v1/operator/tokens', { label, permissions, reauth_code: reauthCode }),
  // Trials (#242): the cohort report, the workspaces in a trial, the E3 drafts to review, and a pause of their emails.
  trials: () => call<{ items: TrialWorkspace[] }>('GET', '/api/v1/operator/trials?limit=200'),
  activation: (from: string) => call<ActivationReport>('GET', `/api/v1/operator/trials/activation?from=${from}`),
  lifecycleEmails: (status: LifecycleEmail['status']) => call<{ items: LifecycleEmail[] }>('GET', `/api/v1/operator/lifecycle-emails?status=${status}`),
  // key is the review's own: a second press of the same review is answered without sending again.
  sendLifecycleEmail: (email: LifecycleEmail, body: { subject: string; body: string }, key: string) =>
    call<LifecycleEmail>('POST', `/api/v1/operator/lifecycle-emails/${email.workspace_id}/${email.key}/send`, body, { 'Idempotency-Key': key }),
  discardLifecycleEmail: (email: LifecycleEmail, key: string) =>
    call<LifecycleEmail>('POST', `/api/v1/operator/lifecycle-emails/${email.workspace_id}/${email.key}/discard`, undefined, { 'Idempotency-Key': key }),
  pauseTrial: (id: string) => call<Schemas['TrialEmailPause']>('PUT', `/api/v1/operator/trials/${id}/pause`, { hours: 48 }),
  resumeTrial: (id: string) => call<Schemas['TrialEmailPause']>('DELETE', `/api/v1/operator/trials/${id}/pause`),
  logout: () => call<void>('POST', '/api/v1/operator/auth/logout'),
  redeem: (token: string) => call<SignInStep>('POST', '/api/v1/operator/auth/redeem', { token }, {}, false),
  confirmCode: (ticket: string, code: string) => call<SignInStep>('POST', '/api/v1/operator/auth/totp', { ticket, code }, {}, false),
  cloudSignIn: (sessionToken: string) => call<SignInStep>('POST', '/api/v1/operator/auth/cloud', undefined, { Authorization: `Bearer ${sessionToken}` }, false),
};
