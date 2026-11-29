import { render, screen } from '@testing-library/react';
import { QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { afterEach, expect, test, vi } from 'vitest';
import { aiApi } from '../../api/ai';
import { api, InvalidRequestError } from '../../api/client';
import { backtestsApi } from '../../api/backtests';
import { createQueryClient } from '../../query-client';

// A self-hosted server without an AI key (R10): no provider of its own and none in the workspace. The backtest says how
// to add one, on the report and in Settings → AI → Backtest, and offers no Run that could not start.
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, className }: { children: ReactNode; className?: string }) => <a href="#" className={className}>{children}</a>,
  useNavigate: () => vi.fn(),
}));
const { BacktestReportRoute } = await import('./backtest-route');
const { BacktestSettingsPanel } = await import('./backtest-entry');

afterEach(() => { vi.restoreAllMocks(); });

function serverWithoutKey() {
  vi.spyOn(api, 'me').mockResolvedValue({ permissions: ['ai_settings:update', 'conversations:read', 'messages:read', 'results:read'], timezone: 'UTC' } as never);
  vi.spyOn(backtestsApi, 'list').mockResolvedValue({ items: [], first_run: null });
  vi.spyOn(backtestsApi, 'estimate').mockRejectedValue(new InvalidRequestError('Reply drafts has no provider.', { code: 'ai_feature_off' }));
  const settings = vi.spyOn(aiApi, 'settings').mockResolvedValue({ server: null, providers: [], slots: [] } as never);
  return settings;
}

test('the report of a server without an AI key says to add a provider, with its step', async () => {
  const settings = serverWithoutKey();
  render(<QueryClientProvider client={createQueryClient()}><BacktestReportRoute search={{}} onSearch={() => {}} /></QueryClientProvider>);
  expect(await screen.findByRole('heading', { name: 'Add an AI provider to run a backtest' })).toBeInTheDocument();
  expect(screen.getByText('Drafts and scores come from a model you choose.')).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Add provider' })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Run backtest' })).not.toBeInTheDocument();
  expect(settings).toHaveBeenCalled();
});

test('the Settings tab of a server without an AI key opens Add provider instead of a Run that cannot start', async () => {
  serverWithoutKey();
  const addProvider = vi.fn();
  render(<QueryClientProvider client={createQueryClient()}><BacktestSettingsPanel isAdmin timezone="UTC" steps={{ openFeatures: () => {}, addProvider }} /></QueryClientProvider>);
  (await screen.findByRole('button', { name: 'Add provider' })).click();
  expect(addProvider).toHaveBeenCalled();
  expect(screen.queryByRole('button', { name: 'Run backtest' })).not.toBeInTheDocument();
});
