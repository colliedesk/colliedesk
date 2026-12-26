import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import type { ChannelDetail } from '../../api/channels';
import { hardwareCenter, json, primaryCenter, serve } from '../../features/kb/kb.test.fixture';
import { Connect, Tabs } from './panels';

afterEach(() => vi.unstubAllGlobals());

const channel = (helpCenterID: string, name: string, enabled = true): ChannelDetail => ({
  id: '12121212-1212-4121-8121-121212121212', type: 'help_center_request', name: 'Help center requests', enabled, status: { state: 'working', reason_code: null, message: null },
  summary: '', capabilities: ['form'], held_count: 0, unsent_count: 0, last_inbound_at: null, help_center_id: helpCenterID, help_center_name: name,
  created_at: '2026-12-17T00:00:00Z', updated_at: '2026-12-17T00:00:00Z',
  config: { help_center_id: helpCenterID, form_url: 'https://desk.example.com/help/acme/hardware/requests/new', requests_url: 'https://desk.example.com/help/acme/hardware/requests' },
});

const open = (node: React.ReactNode) => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{node}</QueryClientProvider>);

test('the channel page links its two pages and the help center card that turns it on or off, by id for a help center other than the primary', async () => {
  serve({ 'GET /api/v1/help-centers': () => json(200, { help_centers: [primaryCenter, { ...hardwareCenter, enabled: true }], limit: 20 }) });
  open(<Tabs.pages channel={channel(hardwareCenter.id, 'Hardware')} canManage timezone="UTC" />);
  expect(screen.getByText('Customers can submit requests and see them in My requests.')).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Submit a request' })).toHaveAttribute('href', 'https://desk.example.com/help/acme/hardware/requests/new?colliedesk_team=1');
  expect(screen.getByRole('link', { name: 'My requests' })).toHaveAttribute('href', 'https://desk.example.com/help/acme/hardware/requests?colliedesk_team=1');
  expect(await screen.findByRole('link', { name: 'Open Hardware settings' })).toHaveAttribute('href', `/knowledge/settings/help-centers/${hardwareCenter.id}#help-center-requests-heading`);
});

test('while the help center is off its two request pages answer a 404, so the channel page says how to open them instead of linking them', async () => {
  serve({ 'GET /api/v1/help-centers': () => json(200, { help_centers: [primaryCenter, { ...hardwareCenter, enabled: false }], limit: 20 }) });
  open(<Tabs.pages channel={channel(hardwareCenter.id, 'Hardware')} canManage timezone="UTC" />);
  expect(await screen.findByText('Turn the help center on to open its public page.')).toBeInTheDocument();
  expect(screen.queryByRole('link', { name: 'Submit a request' })).not.toBeInTheDocument();
  expect(screen.queryByRole('link', { name: 'My requests' })).not.toBeInTheDocument();
  expect(screen.queryByText('Customers can submit requests and see them in My requests.')).not.toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Open Hardware settings' })).toBeInTheDocument();
});

test('the primary\'s channel, turned off, says so and links the primary card', async () => {
  serve({ 'GET /api/v1/help-centers': () => json(200, { help_centers: [primaryCenter, hardwareCenter], limit: 20 }) });
  open(<Tabs.pages channel={channel(primaryCenter.id, 'Acme help', false)} canManage timezone="UTC" />);
  expect(screen.getByText('Customers can’t submit requests on the help center.')).toBeInTheDocument();
  expect(await screen.findByRole('link', { name: 'Open Acme help settings' })).toHaveAttribute('href', '/knowledge/settings#help-center-requests-heading');
});

test('Add channel never adds one: it says where each help center turns it on', () => {
  open(<Connect canManage timezone="UTC" create={vi.fn()} />);
  expect(screen.getByRole('link', { name: 'Open help center settings' })).toHaveAttribute('href', '/knowledge/settings#help-center-requests-heading');
});
