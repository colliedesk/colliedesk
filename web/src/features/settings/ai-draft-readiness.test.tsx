import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import type { AutoAnswerReadiness } from '../../api/auto-answer';
import { DraftReadiness } from './ai-draft-readiness';

afterEach(() => vi.unstubAllGlobals());

const article = (n: number, change: Partial<AutoAnswerReadiness['articles'][number]> = {}) => ({
  id: `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`, number: n, title: `Article ${n}`, sent_as_written: 4, needed: 10, since: null,
  since_reason: null, from_gap: false, public: true, gate: 'closed' as const, missing: ['sent_as_written' as const], ...change });

function serve(body: AutoAnswerReadiness | null) {
  vi.stubGlobal('fetch', vi.fn(async () => (body ? new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } })
    : new Response('{}', { status: 500 }))));
}

const show = (access = { isAdmin: false, readsRows: false }) => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
  <DraftReadiness timezone="UTC" access={access} /></QueryClientProvider>);

const noImport = { source: 'none' as const, has_import: false, needed: 300, replay: null, drafts_model: 'claude-sonnet-5-5', history_used_up: false, resolved_to_recheck: 0, gate: 'open' as const, missing: [] };
const needsCheck = { source: 'none' as const, has_import: true, needed: 300, replay: null, drafts_model: 'claude-sonnet-5-5', history_used_up: false, resolved_to_recheck: 0, gate: 'closed' as const, missing: ['replay' as const] };
const extra = { sender_check: { on: true, reason: null }, auto_send: { level_anywhere: false, sent_today: 0, to_check: 0, locked_reason: null } };
const readiness = (change: Partial<AutoAnswerReadiness> = {}): AutoAnswerReadiness => ({ ...extra, measuring: true, articles_max: 200, workspace: noImport, articles: [], ...change });

test('without imported history the workspace needs nothing more; each article counts drafts sent as written, resets by people first', async () => {
  serve(readiness({ articles: [
    article(1, { sent_as_written: 9 }),
    article(2, { title: 'Reset your password', sent_as_written: 12, gate: 'open', missing: [] }),
    article(3, { title: 'Refunds', sent_as_written: 2, since: '2026-11-27T09:00:00Z', since_reason: 'didnt' }),
    article(4, { title: 'Invoices', sent_as_written: 0, since: '2026-11-28T09:00:00Z', since_reason: 'check_wrong' }),
    article(5, { title: 'Shipping', sent_as_written: 5, since: '2026-11-20T09:00:00Z', since_reason: 'edited' }),
  ] }));
  show();
  const list = await screen.findByRole('list', { name: 'Would send by itself' });
  const rows = within(list).getAllByRole('listitem');
  expect(rows.map((row) => row.textContent)).toEqual([
    'Workspace: no imported historyEach article earns it on its own.',
    'Invoices0 of 10 sent as written · since a person checked it wrong, Nov 28Review article',
    'Refunds2 of 10 sent as written · since a customer said it didn’t help, Nov 27Review article',
    'Article 19 of 10 sent as written',
    'Shipping5 of 10 sent as written · since the article was edited, Nov 20',
    'Reset your passwordReady · 12 sent as written',
  ]);
  expect(rows.map((row) => row.getAttribute('data-gate'))).toEqual(['open', 'closed', 'closed', 'closed', 'closed', 'open']);
  expect(within(rows[2]).getByRole('link', { name: 'Review article: Refunds' })).toHaveAttribute('href', `/knowledge/articles/${article(3).id}`);
  // An edit is the team's own change: no Review article.
  expect(within(rows[4]).queryByRole('link', { name: /Review article/ })).toBeNull();
  expect(screen.getByRole('button', { name: 'About Would send by itself' })).toHaveAccessibleDescription(/10 drafts that cited it were sent as written/);
});

test('imported history needs a check on past conversations before AI sends, and a ready article waits for it', async () => {
  serve(readiness({ workspace: needsCheck, articles: [article(1, { sent_as_written: 10, gate: 'open', missing: [] })] }));
  show();
  const list = await screen.findByRole('list', { name: 'Would send by itself' });
  const rows = within(list).getAllByRole('listitem');
  expect(rows[0]).toHaveTextContent('Workspace: needs a check on your past conversationsAn admin starts it here; Auto needs 0 wrong.');
  expect(rows[0]).toHaveAttribute('data-gate', 'closed');
  expect(rows[1]).toHaveTextContent('Article 110 sent as written · waits for the workspace check');
  expect(rows[1]).toHaveAttribute('data-gate', 'waiting');
});

test('a passed check shows its model, day and four numbers', async () => {
  serve(readiness({ workspace: { source: 'replay', has_import: true, needed: 300, gate: 'open', missing: [], drafts_model: 'claude-sonnet-5-5', history_used_up: false, resolved_to_recheck: 0,
    replay: { run_id: '00000000-0000-4000-8000-000000000999', model: 'claude-sonnet-5-5', judge_model: 'claude-haiku-5-5', finished_at: '2026-11-28T10:00:00Z', drafted: 312, sendable: 240, handed: 72, wrong: 0, needs_action: 4, needs_actions: false } } }));
  show();
  const row = within(await screen.findByRole('list', { name: 'Would send by itself' })).getAllByRole('listitem')[0];
  expect(row).toHaveTextContent('Workspace: checked · 0 wrong of 312 drafted');
  expect(row).toHaveTextContent('On claude-sonnet-5-5, Nov 28');
  expect(row).toHaveTextContent('312 drafted · 240 sendable as written · 72 handed to a person · 0 wrong');
  // Without conversations:read the numbers are words, not links.
  expect(within(row).queryByRole('link')).toBeNull();
});

test('long lists fold, and the empty, loading and failed states say so', async () => {
  serve(readiness({ articles: Array.from({ length: 12 }, (_, index) => article(index + 1)) }));
  const first = show();
  const list = await screen.findByRole('list', { name: 'Would send by itself' });
  expect(within(list).getAllByRole('listitem')).toHaveLength(11);
  fireEvent.click(screen.getByRole('button', { name: 'Show all 12' }));
  expect(within(list).getAllByRole('listitem')).toHaveLength(13);
  first.unmount();
  serve(readiness({ articles: [] }));
  const second = show();
  expect(await screen.findByText('No draft has cited an article yet.')).toBeVisible();
  second.unmount();
  serve(readiness({ measuring: false }));
  const third = show();
  expect(screen.getByRole('status')).toHaveTextContent('Loading…');
  expect(await screen.findByText('Appears once drafts write themselves.')).toBeVisible();
  third.unmount();
  serve(null);
  show();
  expect(await screen.findByRole('alert')).toHaveTextContent('Readiness could not be loaded.');
  expect(screen.getByRole('button', { name: 'Try again' })).toBeVisible();
});

test('a server that cannot check senders says so first, with how to fix it', async () => {
  serve(readiness({ sender_check: { on: false, reason: 'not_configured' }, articles: [article(1)] }));
  show();
  const rows = within(await screen.findByRole('list', { name: 'Would send by itself' })).getAllByRole('listitem');
  expect(rows[0]).toHaveTextContent('Sender check: off on this server Learn more');
  expect(rows[0]).toHaveAttribute('data-gate', 'closed');
  expect(rows[1]).toHaveTextContent('Workspace: no imported history');
});

test('a server without a public address says the customer’s link needs the server’s public address', async () => {
  serve(readiness({ auto_send: { ...extra.auto_send, locked_reason: 'feedback_link' } }));
  show();
  const rows = within(await screen.findByRole('list', { name: 'Would send by itself' })).getAllByRole('listitem');
  expect(rows[0]).toHaveTextContent('“It didn’t help” link: needs this server’s public address Learn more');
});

test('an article written from a knowledge gap drafts at once and says so while it earns its 10', async () => {
  serve(readiness({ articles: [article(7, { title: 'Printer warranty', sent_as_written: 0, from_gap: true })] }));
  show();
  const list = await screen.findByRole('list', { name: 'Would send by itself' });
  expect(within(list).getAllByRole('listitem')[1]).toHaveTextContent('Printer warranty0 of 10 sent as written · new from a knowledge gap; drafts already use it');
});

const run = '00000000-0000-4000-8000-000000000999';
const proof = (change = {}) => ({ run_id: run, model: 'claude-sonnet-5-5', judge_model: 'claude-haiku-5-5', finished_at: '2026-11-28T10:00:00Z', drafted: 312, sendable: 240, handed: 70, wrong: 2,
  needs_action: 4, needs_actions: false, ...change });
const imported = (change = {}) => ({ source: 'replay' as const, has_import: true, needed: 300, replay: proof(), drafts_model: 'claude-sonnet-5-5',
  history_used_up: false, resolved_to_recheck: 0, gate: 'closed' as const, missing: ['replay_wrong' as const], ...change });
const admin = { isAdmin: true, readsRows: true };

test('an admin starts the check on past conversations from the workspace row', async () => {
  serve(readiness({ workspace: needsCheck }));
  show(admin);
  const row = within(await screen.findByRole('list', { name: 'Would send by itself' })).getAllByRole('listitem')[0];
  expect(row).toHaveTextContent('AI drafts answers to past questions; Auto needs 0 wrong.');
  expect(within(row).getByRole('button', { name: 'Check AI on 400 past conversations' })).toBeVisible();
});

test('a check with wrong answers says so with a cross and the word, links its numbers, and offers another check', async () => {
  serve(readiness({ workspace: imported() }));
  show(admin);
  const row = within(await screen.findByRole('list', { name: 'Would send by itself' })).getAllByRole('listitem')[0];
  expect(row).toHaveTextContent('Workspace: 2 wrong of 312 drafted · AI does not send');
  expect(row.querySelector('.gate-wrong svg')).not.toBeNull();
  expect(within(row).getByRole('link', { name: '2 wrong: open these replayed conversations' })).toHaveAttribute('href', `/results/backtest/${run}?auto_answer=wrong#rows`);
  expect(within(row).getByRole('link', { name: '312 drafted: open these replayed conversations' })).toHaveAttribute('href', `/results/backtest/${run}#rows`);
  expect(within(row).getByText(/Articles you fix are proven by live drafts/)).toBeVisible();
  expect(within(row).getByRole('button', { name: 'Check another 400 past conversations' })).toBeVisible();
});

test('a zero is never a link, and an agent sees the state without a start button', async () => {
  serve(readiness({ workspace: imported({ replay: proof({ wrong: 0, drafted: 120, sendable: 90, handed: 30 }), missing: ['replay_too_few'] }) }));
  show({ isAdmin: false, readsRows: true });
  const row = within(await screen.findByRole('list', { name: 'Would send by itself' })).getAllByRole('listitem')[0];
  expect(row).toHaveTextContent('Workspace: only 120 questions could be checked (needs 300)');
  expect(within(row).queryByRole('link', { name: /0 wrong/ })).toBeNull();
  expect(within(row).queryByRole('button')).toBeNull();
});

test('a check on another model asks for one on the model drafts use now', async () => {
  serve(readiness({ workspace: imported({ replay: proof({ wrong: 0, model: 'claude-sonnet-5-0' }), missing: ['replay_model'] }) }));
  show(admin);
  const row = within(await screen.findByRole('list', { name: 'Would send by itself' })).getAllByRole('listitem')[0];
  expect(row).toHaveTextContent('Workspace: checked on claude-sonnet-5-0; drafts now use claude-sonnet-5-5');
  expect(within(row).getByRole('button', { name: 'Run the replay for claude-sonnet-5-5' })).toHaveTextContent('Run the replay for the new model');
});

test('a running check says so with the way to it; with history used up a check of too few still keeps AI from sending', async () => {
  serve(readiness({ workspace: imported({ replay: proof({ finished_at: null }), missing: ['replay'] }) }));
  const first = show(admin);
  const row = within(await screen.findByRole('list', { name: 'Would send by itself' })).getAllByRole('listitem')[0];
  expect(row).toHaveTextContent('Workspace: checking past conversations');
  expect(within(row).getByRole('link', { name: 'Open the run' })).toHaveAttribute('href', `/results/backtest/${run}`);
  first.unmount();
  serve(readiness({ workspace: imported({ missing: ['replay_too_few'], history_used_up: true, resolved_to_recheck: 50, replay: proof({ drafted: 250, sendable: 200, handed: 50, wrong: 0 }) }) }));
  show(admin);
  const used = within(await screen.findByRole('list', { name: 'Would send by itself' })).getAllByRole('listitem')[0];
  expect(used).toHaveAttribute('data-gate', 'closed');
  expect(used).toHaveTextContent('Workspace: 250 of 300 drafted, 0 wrong · AI does not send');
  expect(used).toHaveTextContent('Too few past conversations are left to check. Check again when 50 more conversations are resolved.');
  expect(used).not.toHaveTextContent('each article earns it on its own');
  expect(within(used).queryByRole('button')).toBeNull();
});

test('a check with wrong answers that used up the past conversations keeps AI from sending until more are resolved', async () => {
  serve(readiness({ workspace: imported({ history_used_up: true, resolved_to_recheck: 249 }) }));
  show(admin);
  const row = within(await screen.findByRole('list', { name: 'Would send by itself' })).getAllByRole('listitem')[0];
  expect(row).toHaveAttribute('data-gate', 'closed');
  expect(row).toHaveTextContent('Workspace: 2 wrong of 312 drafted · AI does not send');
  expect(row).toHaveTextContent('Check again when 249 more conversations are resolved. Meanwhile, fix the articles the wrong answers cited.');
  expect(row).not.toHaveTextContent('each article earns it on its own');
  expect(within(row).getByRole('link', { name: '2 wrong: open these replayed conversations' })).toHaveAttribute('href', `/results/backtest/${run}?auto_answer=wrong#rows`);
  expect(within(row).queryByRole('button')).toBeNull();
});

test('a team-only article is listed with its count, but says AI never sends from it, even when its count is met', async () => {
  serve(readiness({ articles: [article(1, { title: 'Staff refunds', sent_as_written: 12, gate: 'open', missing: [], public: false })] }));
  show();
  const list = await screen.findByRole('list', { name: 'Would send by itself' });
  const row = within(list).getAllByRole('listitem')[1];
  expect(row).toHaveTextContent('Staff refundsTeam-only: AI never sends from it');
  expect(row).toHaveAttribute('data-gate', 'closed');
});