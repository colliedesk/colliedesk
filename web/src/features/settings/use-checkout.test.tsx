import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, renderHook, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { beforeEach, expect, test, vi } from 'vitest';
import { useCheckout } from './use-checkout';

const open = vi.hoisted(() => vi.fn());
vi.mock('../billing/open-checkout', async (actual) => ({ ...(await actual<typeof import('../billing/open-checkout')>()), openCheckout: open }));

const fetch = vi.fn(async () => new Response(JSON.stringify({ url: 'https://polar.example/checkout/1' }), { status: 200 }));

beforeEach(() => {
  vi.clearAllMocks();
  vi.stubGlobal('fetch', fetch);
});

const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={new QueryClient()}>{children}</QueryClientProvider>;

const sent = () => JSON.parse((fetch.mock.calls[0] as unknown as [string, RequestInit])[1].body as string) as unknown;

test('a checkout from billing names no return page and lands on billing', async () => {
  const { result } = renderHook(() => useCheckout(), { wrapper });
  act(() => result.current.start('founding'));
  await waitFor(() => expect(open).toHaveBeenCalledWith('https://polar.example/checkout/1', undefined));
  expect(sent()).toEqual({ plan: 'founding' });
});

test('a checkout from the results asks to come back to them', async () => {
  const { result } = renderHook(() => useCheckout({ returnTo: 'results' }), { wrapper });
  act(() => result.current.start('founding'));
  await waitFor(() => expect(open).toHaveBeenCalledWith('https://polar.example/checkout/1', '/results?view=history&checkout=success'));
  expect(sent()).toEqual({ plan: 'founding', return_to: 'results' });
});
