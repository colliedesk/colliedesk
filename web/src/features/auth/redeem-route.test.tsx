import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { RedeemRoute } from './redeem-route';

const { api, requestNoContent, real } = vi.hoisted(() => ({
  api: { config: vi.fn(), previewInvite: vi.fn(), redeem: vi.fn() },
  requestNoContent: vi.fn(),
  real: { isRealAction: vi.fn() },
}));
vi.mock('@tanstack/react-router', async (load) => ({ ...(await load<typeof import('@tanstack/react-router')>()), useNavigate: () => vi.fn() }));
vi.mock('../../api/client', async (load) => ({ ...(await load<typeof import('../../api/client')>()), api, requestNoContent }));
// jsdom's events are never trusted, so a test says which events are a person's.
vi.mock('./real-action', async (load) => ({ ...(await load<typeof import('./real-action')>()), ...real }));

const preview = { state: 'pending', workspace_name: 'Acme', invited_by: 'Sam Lee', email: 'bob@acme.example', roles: ['Agent'], expires_at: '2099-01-01T00:00:00Z' };
function show(token: string) {
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><RedeemRoute token={token} /></QueryClientProvider>);
}
const actions = () => {
  fireEvent.pointerMove(window);
  fireEvent.pointerDown(window);
  fireEvent.keyDown(window, { key: 'Tab' });
  fireEvent.wheel(window);
  fireEvent.touchStart(window);
};

beforeEach(async () => {
  vi.clearAllMocks();
  const actual = await vi.importActual<typeof import('./real-action')>('./real-action');
  real.isRealAction.mockImplementation(actual.isRealAction);
  api.config.mockResolvedValue({ billing: { enabled: false }, cloud_sign_in: { enabled: false, publishable_key: null }, signup: { enabled: false }, workspace_hosts: false, app_origin: '' });
  api.previewInvite.mockResolvedValue(preview);
  requestNoContent.mockResolvedValue(undefined);
});
afterEach(cleanup);

test('a page only loaded, or driven by a script, says nothing was opened', async () => {
  show('tok');
  expect(await screen.findByRole('button', { name: /Join/ })).toBeInTheDocument();
  actions();
  expect(requestNoContent).not.toHaveBeenCalled();
});

test('the first thing a person does on the invite page says it was opened, once', async () => {
  real.isRealAction.mockReturnValue(true);
  show('tok');
  await screen.findByRole('button', { name: /Join/ });
  actions();
  actions();
  expect(requestNoContent).toHaveBeenCalledTimes(1);
  expect(requestNoContent).toHaveBeenCalledWith('/api/v1/auth/invite-opened', expect.objectContaining({ method: 'PUT', body: JSON.stringify({ token: 'tok' }) }));
});

test('a refused report changes nothing the person sees', async () => {
  real.isRealAction.mockReturnValue(true);
  requestNoContent.mockRejectedValue(new Error('429'));
  show('tok');
  await screen.findByRole('button', { name: /Join/ });
  fireEvent.pointerDown(window);
  await new Promise((resolve) => { setTimeout(resolve, 20); });
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
});

test('an invite that no longer works reports nothing', async () => {
  real.isRealAction.mockReturnValue(true);
  api.previewInvite.mockResolvedValue({ ...preview, state: 'revoked' });
  show('tok');
  await screen.findByRole('heading', { name: 'This invite no longer works' });
  actions();
  expect(requestNoContent).not.toHaveBeenCalled();
});

test('a link that is not an invite reports nothing', async () => {
  real.isRealAction.mockReturnValue(true);
  api.previewInvite.mockRejectedValue(new Error('401'));
  show('pairing');
  await screen.findByRole('button');
  actions();
  expect(requestNoContent).not.toHaveBeenCalled();
});

test('an action counts only on a page that shows', async () => {
  const { isRealAction } = await vi.importActual<typeof import('./real-action')>('./real-action');
  const trusted = { isTrusted: true } as Event;
  expect(isRealAction(trusted)).toBe(true);
  const state = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
  expect(isRealAction(trusted)).toBe(false);
  expect(isRealAction({ isTrusted: false } as Event)).toBe(false);
  state.mockRestore();
});
