import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { PermissionsContext } from '../../lib/permissions-context';
import { KBHead } from './kb-ui';
import type { HeadProps } from './kb-ui';
import { pendingLimitMs, prefetchReviewsTab, prefetchWaitMs } from './reviews-tab';
import { collection, ids, json, me, primaryCenter, serve } from './kb.test.fixture';
import { permissionsOf } from '../../test-roles';

afterEach(() => { vi.unstubAllGlobals(); });

const review = { id: 'aaaaaaaa-aaaa-4aaa-8aaa-000000000001', article_id: ids.article, article_title: 'Reset', locale: null, state: 'open', note: '', content_hash: 'a'.repeat(64),
  current: true, reviewers: [{ agent_id: me.agent.id, name: 'Ada', seen_at: null }], requested_by: null, requested_by_token: null, decided_by: null,
  decided_by_token: null, decided_at: null, decision_note: '', supersedes_review_id: null, created_at: '2026-10-02T00:00:00Z' };

// held answers each of the three questions the Reviews tab asks when its promise is resolved.
function held() {
  let answer = () => undefined as void;
  const gate = new Promise<void>((resolve) => { answer = resolve; });
  return { gate, answer: () => answer() };
}

function server(waiting: unknown[], approval: boolean, gate?: Promise<void>) {
  const later = async (response: Response) => { await gate; return response; };
  return serve({
    'GET /api/v1/kb/reviews': () => later(json(200, { reviews: waiting })),
    'GET /api/v1/help-center': () => later(json(200, { ...primaryCenter, require_approval: approval })),
    'GET /api/v1/kb/collections': () => later(json(200, { items: [collection(ids.guides, 'Guides', null, 1)] })),
  });
}

function head(current: HeadProps['current'] = 'articles', client = new QueryClient({ defaultOptions: { queries: { retry: false } } }), permissions = me.permissions, articles?: HeadProps['articles']) {
  const view = (count: HeadProps['articles']) => (<QueryClientProvider client={client}><PermissionsContext.Provider value={permissions}><KBHead current={current} heading="Knowledge base" articles={count} /></PermissionsContext.Provider></QueryClientProvider>);
  const { rerender } = render(view(articles));
  recount = (count) => rerender(view(count));
  return screen.getByRole('navigation', { name: 'Knowledge base sections' });
}
// recount draws the last head again, as its page does once it knows the article count.
let recount: (count: HeadProps['articles']) => void;

const link = (nav: HTMLElement, name: string) => nav.querySelector<HTMLElement>(`a[href="${{ Articles: '/knowledge', Media: '/knowledge/media', Languages: '/knowledge/languages', Templates: '/knowledge/templates', Reviews: '/knowledge/reviews', Searches: '/knowledge/searches', Gaps: '/knowledge/gaps', Settings: '/knowledge/settings' }[name]}"]`);

test('until the Reviews tab is decided, it and every tab after it keep their place, hidden and out of reach', async () => {
  const wait = held();
  server([], false, wait.gate);
  const nav = head();
  expect(nav).toHaveAttribute('data-pending');
  for (const name of ['Reviews', 'Searches', 'Gaps', 'Settings']) {
    expect(link(nav, name), name).toHaveAttribute('data-pending');
    expect(link(nav, name), name).toHaveAttribute('inert');
  }
  for (const name of ['Articles', 'Media', 'Languages', 'Templates']) {
    expect(link(nav, name), name).not.toHaveAttribute('data-pending');
    expect(link(nav, name), name).not.toHaveAttribute('inert');
  }
  expect(link(nav, 'Reviews')!.querySelector('.kb-review-badge')).toBeNull();
  expect(nav).not.toHaveAttribute('data-more-end');
  wait.answer();
  await waitFor(() => expect(nav).not.toHaveAttribute('data-pending'));
  expect(link(nav, 'Reviews')).toBeNull();
  for (const name of ['Searches', 'Gaps', 'Settings']) {
    expect(link(nav, name), name).not.toHaveAttribute('data-pending');
    expect(link(nav, name), name).not.toHaveAttribute('inert');
  }
});

test('texts waiting for me show Reviews with its count, before Searches', async () => {
  server([review, { ...review, id: 'aaaaaaaa-aaaa-4aaa-8aaa-000000000002' }], false);
  const nav = head();
  await waitFor(() => expect(nav).not.toHaveAttribute('data-pending'));
  const tabs = within(nav).getAllByRole('link').map((tab) => tab.getAttribute('href'));
  expect(tabs.indexOf('/knowledge/reviews')).toBe(tabs.indexOf('/knowledge/searches') - 1);
  expect(within(nav).getByRole('link', { name: 'Reviews, 2 waiting for you' })).not.toHaveAttribute('inert');
});

test('a help center that asks approval shows Reviews with nothing waiting', async () => {
  server([], true);
  const nav = head();
  await waitFor(() => expect(nav).not.toHaveAttribute('data-pending'));
  expect(within(nav).getByRole('link', { name: 'Reviews' })).not.toHaveAttribute('inert');
});

test('answers fetched before the head draws leave nothing to wait for', async () => {
  server([], false);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData(['me'], me);
  await prefetchReviewsTab(client);
  const nav = head('articles', client);
  expect(nav).not.toHaveAttribute('data-pending');
  expect(link(nav, 'Reviews')).toBeNull();
  expect(link(nav, 'Searches')).not.toHaveAttribute('inert');
});

test('on the Reviews page its tab is not waited for', () => {
  const wait = held();
  server([], false, wait.gate);
  const nav = head('reviews');
  expect(nav).not.toHaveAttribute('data-pending');
  expect(link(nav, 'Reviews')).toHaveAttribute('aria-current', 'page');
  expect(link(nav, 'Searches')).not.toHaveAttribute('inert');
  wait.answer();
});

test('ahead of a role that may not read the knowledge base, nothing is asked', async () => {
  const calls = server([], false);
  const client = new QueryClient();
  client.setQueryData(['me'], { ...me, permissions: ['help_center:read'] });
  await prefetchReviewsTab(client);
  expect(calls).toEqual([]);
});

test('a loader waits a short while at most for answers that do not come', async () => {
  vi.useFakeTimers();
  try {
    server([], false, new Promise(() => undefined));
    const client = new QueryClient();
    client.setQueryData(['me'], me);
    let settled = false;
    void prefetchReviewsTab(client).then(() => { settled = true; });
    await vi.advanceTimersByTimeAsync(prefetchWaitMs - 1);
    expect(settled).toBe(false);
    await vi.advanceTimersByTimeAsync(1);
    expect(settled).toBe(true);
  } finally {
    vi.useRealTimers();
  }
});

test('a role that reads only the help center never waits, and asks nothing about reviews', () => {
  const calls = server([], false, new Promise(() => undefined));
  const nav = head('settings', undefined, ['help_center:read']);
  expect(nav).not.toHaveAttribute('data-pending');
  expect(within(nav).getAllByRole('link').map((tab) => tab.textContent)).toEqual(['Settings']);
  expect(calls.filter((call) => call.path.startsWith('/api/v1/kb/'))).toEqual([]);
});

test('roles stay what they were: an agent sees the same tabs once decided', async () => {
  server([], false);
  const nav = head('articles', undefined, permissionsOf('agent'));
  await waitFor(() => expect(nav).not.toHaveAttribute('data-pending'));
  expect(link(nav, 'Articles')).not.toBeNull();
});

test('answers that never come stop hiding the tabs after a while: they show, decided by what is known', async () => {
  vi.useFakeTimers();
  try {
    server([], false, new Promise(() => undefined));
    const nav = head('settings');
    expect(nav).toHaveAttribute('data-pending');
    await act(async () => { await vi.advanceTimersByTimeAsync(pendingLimitMs); });
    expect(nav).not.toHaveAttribute('data-pending');
    expect(link(nav, 'Reviews')).toBeNull();
    for (const name of ['Searches', 'Gaps', 'Settings']) expect(link(nav, name), name).not.toHaveAttribute('inert');
  } finally {
    vi.useRealTimers();
  }
});

test('the current tab is brought into the row sideways only, never by scrolling the page', async () => {
  const wait = held();
  server([], false, wait.gate);
  const into = vi.fn();
  const before = Element.prototype.scrollIntoView;
  Element.prototype.scrollIntoView = into;
  const sizes = { scrollWidth: 400, clientWidth: 100 };
  const restore = (['scrollWidth', 'clientWidth'] as const).map((key) => {
    const was = Object.getOwnPropertyDescriptor(HTMLElement.prototype, key);
    Object.defineProperty(HTMLElement.prototype, key, { configurable: true, get: () => sizes[key] });
    return () => (was ? Object.defineProperty(HTMLElement.prototype, key, was) : undefined);
  });
  const rect = HTMLElement.prototype.getBoundingClientRect;
  // The row starts at 16 px and is 100 px wide; the current tab (Gaps) is 300 px into it, 40 px wide.
  HTMLElement.prototype.getBoundingClientRect = function box(this: HTMLElement) {
    const left = this.tagName === 'NAV' ? 16 : this.getAttribute('aria-current') === 'page' ? 316 : 16;
    const width = this.tagName === 'NAV' ? 100 : 40;
    return { left, right: left + width, width, top: 0, bottom: 36, height: 36, x: left, y: 0, toJSON: () => ({}) };
  };
  try {
    const nav = head('gaps');
    expect(nav.scrollLeft).toBe(0);
    wait.answer();
    await waitFor(() => expect(nav).not.toHaveAttribute('data-pending'));
    // Its right edge (340 into the row) lands on the row's right edge (100); kb.css's scroll-padding-inline keeps it
    // 24 px clear of the fade in a browser (no stylesheet here).
    await waitFor(() => expect(nav.scrollLeft).toBe(340 - 100));
    expect(into).not.toHaveBeenCalled();
  } finally {
    HTMLElement.prototype.getBoundingClientRect = rect;
    restore.forEach((undo) => undo());
    Element.prototype.scrollIntoView = before;
  }
});

test('Reviews waits for the collections too: the Articles count they bring never moves it', async () => {
  const collectionsLater = held();
  serve({
    'GET /api/v1/kb/reviews': () => json(200, { reviews: [review] }),
    'GET /api/v1/help-center': () => json(200, { ...primaryCenter, require_approval: true }),
    'GET /api/v1/kb/collections': async () => { await collectionsLater.gate; return json(200, { items: [collection(ids.guides, 'Guides', null, 1)] }); },
  });
  const nav = head();
  await waitFor(() => expect(nav.querySelector('.kb-review-badge')).toBeNull());
  await new Promise((done) => { setTimeout(done, 50); });
  expect(nav).toHaveAttribute('data-pending');
  collectionsLater.answer();
  await waitFor(() => expect(nav).not.toHaveAttribute('data-pending'));
  expect(within(nav).getByRole('link', { name: 'Reviews, 1 waiting for you' })).not.toHaveAttribute('inert');
});

test('a tab reached with the keyboard is brought into the row sideways, clear of either edge', async () => {
  server([], true);
  const sizes = { scrollWidth: 400, clientWidth: 100 };
  const restore = (['scrollWidth', 'clientWidth'] as const).map((key) => {
    const was = Object.getOwnPropertyDescriptor(HTMLElement.prototype, key);
    Object.defineProperty(HTMLElement.prototype, key, { configurable: true, get: () => sizes[key] });
    return () => (was ? Object.defineProperty(HTMLElement.prototype, key, was) : undefined);
  });
  const rect = HTMLElement.prototype.getBoundingClientRect;
  // The row starts at 16 px, 100 px wide; Searches sits 80 px into it (half under the end), Articles 10 px before it.
  HTMLElement.prototype.getBoundingClientRect = function box(this: HTMLElement) {
    const left = this.tagName === 'NAV' ? 16 : this.getAttribute('href') === '/knowledge/searches' ? 96 : this.getAttribute('href') === '/knowledge' ? 6 : 16;
    const width = this.tagName === 'NAV' ? 100 : 40;
    return { left, right: left + width, width, top: 0, bottom: 36, height: 36, x: left, y: 0, toJSON: () => ({}) };
  };
  try {
    const nav = head('templates');
    await waitFor(() => expect(nav).not.toHaveAttribute('data-pending'));
    nav.scrollLeft = 0;
    // A pointer that focuses a tab on its way to a click moves nothing: the row moving under it would lose the click.
    fireEvent.focus(link(nav, 'Searches')!);
    expect(nav.scrollLeft).toBe(0);
    // Tab and Shift+Tab end on the tab they reach (its keyup).
    fireEvent.keyUp(link(nav, 'Searches')!, { key: 'Tab' });
    expect(nav.scrollLeft).toBe(80 + 40 - 100);
    nav.scrollLeft = 50;
    fireEvent.keyUp(link(nav, 'Articles')!, { key: 'Tab', shiftKey: true });
    expect(nav.scrollLeft).toBe(50 - 10);
    nav.scrollLeft = 0;
    fireEvent.keyUp(link(nav, 'Searches')!, { key: 'Enter' });
    expect(nav.scrollLeft).toBe(0);
  } finally {
    HTMLElement.prototype.getBoundingClientRect = rect;
    restore.forEach((undo) => undo());
  }
});

test('while the Articles count is on its way, the tabs after it keep their place unseen, so the count moves none of them', async () => {
  const reviewsLater = held();
  serve({
    'GET /api/v1/kb/reviews': async () => { await reviewsLater.gate; return json(200, { reviews: [] }); },
    'GET /api/v1/help-center': () => json(200, primaryCenter),
    'GET /api/v1/kb/collections': () => json(200, { items: [collection(ids.guides, 'Guides', null, 1)] }),
  });
  const nav = head('articles', undefined, me.permissions, 'pending');
  expect(link(nav, 'Articles')).toHaveTextContent(/^Articles$/);
  expect(link(nav, 'Articles')).not.toHaveAttribute('inert');
  for (const name of ['Media', 'Languages', 'Templates', 'Searches']) expect(link(nav, name), name).toHaveAttribute('inert');
  // With the count they show, though the Reviews tab further on is still waited for.
  recount(3);
  expect(link(nav, 'Articles')).toHaveTextContent('Articles3');
  for (const name of ['Media', 'Languages', 'Templates']) expect(link(nav, name), name).not.toHaveAttribute('data-pending');
  expect(link(nav, 'Searches')).toHaveAttribute('inert');
  reviewsLater.answer();
  await waitFor(() => expect(nav).not.toHaveAttribute('data-pending'));
});

test('an Articles count that never comes stops hiding the tabs after a while', async () => {
  vi.useFakeTimers();
  try {
    server([], false, new Promise(() => undefined));
    const nav = head('media', undefined, me.permissions, 'pending');
    expect(link(nav, 'Media')).toHaveAttribute('inert');
    await act(async () => { await vi.advanceTimersByTimeAsync(pendingLimitMs); });
    for (const name of ['Media', 'Languages', 'Templates', 'Searches']) expect(link(nav, name), name).not.toHaveAttribute('inert');
  } finally {
    vi.useRealTimers();
  }
});
