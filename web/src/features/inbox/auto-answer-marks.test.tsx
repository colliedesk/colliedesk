import { readFileSync } from 'node:fs';
import { render, screen, within } from '@testing-library/react';
import { expect, test } from 'vitest';
import type { Message } from '../../api/schemas';
import type { AIDraft } from './ai-draft-api';
import { decidedAutomatic } from './ai-draft-api';
import { TimelinePanel } from './timeline-panel';

const conversation = '11111111-1111-4111-8111-111111111111';
const base = { reply_number: null, conversation_id: conversation, author_agent_id: null, author_name: 'Sam', body_html: null, origin: null, attachments: [], cc: [],
  delivery: null, email: null, agent_token: null, ai_draft_outcome: null, ai_draft_source: null, drafted_by: null, agent_request_id: null };
const asked: Message = { ...base, id: '22222222-2222-4222-8222-222222222222', kind: 'incoming', body: 'My printer jams.', author_name: null, created_at: '2026-11-20T10:00:00Z', ai_draft_id: null };
const sent: Message = { ...base, id: '33333333-3333-4333-8333-333333333333', kind: 'outgoing', body: 'Open tray two.', created_at: '2026-11-20T10:05:00Z',
  ai_draft_id: '44444444-4444-4444-8444-444444444444', ai_draft_outcome: 'sent_edited', ai_draft_source: 'ai' };
const later: Message = { ...base, id: '55555555-5555-4555-8555-555555555555', kind: 'incoming', body: 'Still jammed.', author_name: null, created_at: '2026-11-21T09:00:00Z', ai_draft_id: null };

const article = (title: string, gate: 'open' | 'closed') => ({ id: crypto.randomUUID(), number: 1, title, sent_as_written: gate === 'open' ? 10 : 3, needed: 10,
  since: null, since_reason: null, from_gap: false, public: true, gate, missing: gate === 'open' ? [] : ['sent_as_written' as const] });
const gate = { source: 'none' as const, has_import: false, needed: 300, replay: null, drafts_model: 'claude-sonnet-5-5', history_used_up: false, resolved_to_recheck: 0, gate: 'open' as const, missing: [] };

function draft(change: Partial<AIDraft>): AIDraft {
  return { id: crypto.randomUUID(), conversation_id: conversation, status: 'ready', source: 'ai', cc: null, written_by: null, files: [], error_code: null, prompt: '', text: 'Hi',
    missing_info: null, sources: [], lookups: [], warnings: [], model: 'claude-sonnet-5-5', outcome: null, similarity: null, sent_message_id: null, requested_by_agent_id: null,
    automatic: true, answers_message_id: asked.id, reply_needed: true, created_at: '2026-11-20T10:01:00Z', ready_at: '2026-11-20T10:01:00Z', decided_at: null,
    decided_by_name: null, restored_at: null, auto_send_candidate: true, would_auto_send: true, auto_send_excluded: null, gate_snapshot: null, auto_send_at: null, auto_send_stopped_at: null, auto_send_stopped_reason: null, auto_send_stopped_by_name: null, procedure: null, procedure_pick: null, procedure_chosen_by: null, ...change };
}

const sentDraft = (change: Partial<AIDraft> = {}) => draft({ id: sent.ai_draft_id!, outcome: 'sent_edited', similarity: 0.6, sent_message_id: sent.id,
  decided_at: sent.created_at, decided_by_name: 'Sam', ...change });

test('a reply sent from an automatic draft says AI would have sent it, and nothing else carries the mark', async () => {
  render(<TimelinePanel items={[asked, sent]} timezone="UTC" shadowDrafts={decidedAutomatic([sentDraft()])} />);
  const reply = screen.getAllByRole('article')[1];
  expect(await within(reply).findByText('AI would have sent this')).toBeVisible();
  expect(within(reply).getByRole('button', { name: 'About this mark' })).toHaveAccessibleDescription(/Your decision is the label\./);
  expect(within(screen.getAllByRole('article')[0]).queryByText(/AI would/)).toBeNull();
});

test('an article that is not ready is named, cut to 28 characters, with the full title in the tip', async () => {
  const long = 'Clear a paper jam on the office printer in tray two';
  const drafts = decidedAutomatic([sentDraft({ would_auto_send: false, auto_send_excluded: 'article_not_ready',
    gate_snapshot: { at: '2026-11-20T10:01:00Z', workspace: gate, articles: [article(long, 'closed'), article('Toner', 'open')] } })]);
  render(<TimelinePanel items={[asked, sent]} timezone="UTC" shadowDrafts={drafts} />);
  const words = await screen.findByText(/^AI would not have sent this:/);
  expect(words).toHaveTextContent('AI would not have sent this: “Clear a paper jam on the of…” is not ready yet');
  expect(words).toHaveAttribute('title', long);
  expect(screen.getByRole('button', { name: 'About this mark' })).toHaveAccessibleDescription(new RegExp(`Not ready: ${long}\\.`));
});

test('every reason has its words, and a reason this app does not know says only that AI would not have sent it', async () => {
  const { unmount } = render(<TimelinePanel items={[asked, sent]} timezone="UTC"
    shadowDrafts={decidedAutomatic([sentDraft({ would_auto_send: false, auto_send_candidate: false, auto_send_excluded: 'not_public' })])} />);
  expect(await screen.findByText('AI would not have sent this: it cites a team-only source')).toBeVisible();
  unmount();
  render(<TimelinePanel items={[asked, sent]} timezone="UTC"
    shadowDrafts={decidedAutomatic([sentDraft({ would_auto_send: false, auto_send_candidate: false, auto_send_excluded: null })])} />);
  expect(await screen.findByText('AI would not have sent it')).toBeVisible();
});

test('a person discarding one is a line at that time; a discard on resolve, a newer draft, expiry and a person’s own draft carry none', async () => {
  const drafts = decidedAutomatic([
    draft({ outcome: 'discarded', decided_at: '2026-11-20T11:00:00Z', decided_by_name: 'Sam', would_auto_send: false, auto_send_excluded: 'no_article', auto_send_candidate: false }),
    draft({ outcome: 'discarded', decided_at: '2026-11-20T12:00:00Z', decided_by_name: null }),
    draft({ outcome: 'superseded', decided_at: '2026-11-21T09:01:00Z' }),
    draft({ outcome: 'expired', decided_at: '2026-11-27T10:01:00Z' }),
    draft({ automatic: false, outcome: 'discarded', decided_at: '2026-11-20T11:30:00Z', decided_by_name: 'Sam', would_auto_send: null, auto_send_candidate: null }),
    // Undecided: the server says nothing yet, so it is never marked.
    draft({ would_auto_send: null, auto_send_candidate: null }),
  ]);
  expect(drafts).toHaveLength(1);
  render(<TimelinePanel items={[asked, later]} timezone="UTC" shadowDrafts={drafts} />);
  const event = await screen.findByText(/Sam discarded the AI draft/);
  expect(event).toHaveTextContent('Sam discarded the AI draft · AI would not have sent it');
  // The reason is first in the tip, so the line stays short.
  expect(screen.getByRole('button', { name: 'About this mark' })).toHaveAccessibleDescription(/^AI would not have sent this: it cited no article\./);
  const stack = event.closest('.timeline-stack')!;
  const order = [...stack.querySelectorAll('article, .shadow-event')].map((node) => node.classList.contains('shadow-event') ? 'discard' : 'message');
  expect(order).toEqual(['message', 'discard', 'message']);
});

test('the marks load from their own chunk, never from the first bundle', () => {
  const timeline = readFileSync('src/features/inbox/timeline-panel.tsx', 'utf8');
  expect(timeline).not.toMatch(/from '\.\/auto-answer-marks'/);
  expect(timeline).toMatch(/autoAnswerPart/);
});

test.each([['procedure', 'it follows a procedure, so a person sends it'], ['procedure_pick_failed', 'it could not choose a procedure']] as const)('%s is said in words', async (reason, words) => {
  render(<TimelinePanel items={[asked, sent]} timezone="UTC"
    shadowDrafts={decidedAutomatic([sentDraft({ would_auto_send: false, auto_send_candidate: false, auto_send_excluded: reason })])} />);
  expect(await screen.findByText(`AI would not have sent this: ${words}`)).toBeVisible();
});
