import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { ConflictError } from '../../api/client';
import type { AutoAnswerReadiness } from '../../api/auto-answer';
import { openSheet, page, server, settings, slot } from './ai-fixtures';
import type { AutoSendState } from './auto-send-state';
import { AutoSendDialog } from './ai-level-dialogs';

// Auto on Reply drafts (#281): locked with its reason, a dialog before AI emails customers, lowering with Undo.

const article = (n: number, gate: 'open' | 'closed' = 'open') => ({ id: `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`, number: n, title: `Article ${n}`,
  sent_as_written: gate === 'open' ? 12 : 3, needed: 10, since: null, since_reason: null, from_gap: false, public: true, gate, missing: gate === 'open' ? [] : ['sent_as_written' as const] });
type AutoSend = AutoAnswerReadiness['auto_send'];
const noImport = { source: 'none' as const, has_import: false, needed: 300, replay: null, drafts_model: 'claude-sonnet-5-5', history_used_up: false, resolved_to_recheck: 0, gate: 'open' as const, missing: [] };
function readiness(change: Partial<AutoAnswerReadiness> = {}, autoSend: Partial<AutoSend> = {}): AutoAnswerReadiness {
  return { sender_check: { on: true, reason: null }, auto_send: { level_anywhere: false, sent_today: 0, to_check: 0, locked_reason: null, ...autoSend }, measuring: true,
    articles_max: 200, workspace: noImport, articles: [article(1), article(2), article(3), article(4), article(5, 'closed')], ...change };
}
const state = (data?: AutoAnswerReadiness, change: Partial<AutoSendState> = {}): AutoSendState => ({ readiness: data, loading: false, failed: false, retry: vi.fn(), ...change });
const drafts = (level: 'off' | 'suggest' | 'auto') => slot({ slot: 'draft', source: 'server', model: 'claude-sonnet-5-5', enabled: true, active: true, default_level: level });
const levels = () => within(screen.getByRole('group', { name: 'Reply drafts: default for channels' }));

test('Auto is locked alone while no article is ready, and says why', () => {
  page({ settings: settings({ server, slots: [slot(), drafts('suggest')] }), autoSend: state(readiness({ articles: [article(1, 'closed')] }, { locked_reason: 'gate_closed' })) });
  openSheet('Reply drafts');
  expect(levels().getByRole('radio', { name: 'Auto' })).toBeDisabled();
  expect(levels().getByRole('radio', { name: 'Off' })).toBeEnabled();
  expect(screen.getByRole('button', { name: 'Why Auto is locked' })).toHaveAccessibleDescription(/once an article has 10 drafts from it sent as written/);
});

test('a server that cannot check senders locks Auto first, with how to fix it', () => {
  page({ settings: settings({ server, slots: [slot(), drafts('suggest')] }), autoSend: state(readiness({ sender_check: { on: false, reason: 'not_configured' } }, { locked_reason: 'sender_check' })) });
  openSheet('Reply drafts');
  expect(levels().getByRole('radio', { name: 'Auto' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Why Auto is locked' })).toHaveAccessibleDescription(/email\.trusted_authserv_id/);
});

test('Auto asks first: the ready articles, the hold, the checks, and Cancel keeps the level', async () => {
  const { onSetSlot } = page({ settings: settings({ server, slots: [slot(), drafts('suggest')] }), autoSend: state(readiness()) });
  openSheet('Reply drafts');
  fireEvent.click(levels().getByRole('radio', { name: 'Auto' }));
  const dialog = await screen.findByRole('alertdialog', { name: 'Let AI send replies by itself?' });
  expect(within(dialog).getByText('Ready now: 4 articles')).toBeVisible();
  // At most three titles, then the rest on demand.
  expect(within(dialog).getAllByRole('listitem').filter((item) => /^Article/.test(item.textContent ?? ''))).toHaveLength(3);
  fireEvent.click(within(dialog).getByRole('button', { name: 'and 1 more' }));
  expect(within(dialog).getByText('Article 4')).toBeVisible();
  expect(within(dialog).getByText(/Each reply waits 5 minutes, with Stop/)).toBeVisible();
  expect(within(dialog).getByText('From now on, AI emails your customers without a person reading first.')).toBeVisible();
  expect(within(dialog).getByRole('button', { name: 'Cancel' })).toHaveFocus();
  fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
  expect(onSetSlot).not.toHaveBeenCalled();
  expect(levels().getByRole('radio', { name: 'Suggest' })).toBeChecked();
});

test('Let AI send saves Auto with the confirmation, and a refusal stays in the dialog in its words', async () => {
  const onSetSlot = vi.fn().mockRejectedValueOnce(new ConflictError('No article has earned its gate.', { code: 'gate_closed' })).mockResolvedValue(undefined);
  page({ settings: settings({ server, slots: [slot(), drafts('suggest')] }), autoSend: state(readiness()), onSetSlot });
  openSheet('Reply drafts');
  fireEvent.click(levels().getByRole('radio', { name: 'Auto' }));
  const dialog = await screen.findByRole('alertdialog');
  await act(async () => { fireEvent.click(within(dialog).getByRole('button', { name: 'Let AI send' })); });
  expect(onSetSlot).toHaveBeenLastCalledWith('draft', expect.objectContaining({ default_level: 'auto', confirm_auto_send: true }));
  expect(within(dialog).getByRole('alert')).toHaveTextContent('No article is ready any more, so AI would send nothing.');
  await act(async () => { fireEvent.click(within(dialog).getByRole('button', { name: 'Let AI send' })); });
  await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument());
});

test('the dialog says when readiness is loading, failed, or nothing is ready, and cannot send then', () => {
  const retry = vi.fn();
  const show = (autoSend: AutoSendState) => render(<AutoSendDialog autoSend={autoSend} channel="Support" onClose={vi.fn()} onConfirm={vi.fn()} />);
  const first = show(state(undefined, { loading: true }));
  expect(screen.getByRole('alertdialog', { name: 'Let AI send replies by itself on Support?' })).toBeVisible();
  expect(screen.getByText('Loading…')).toBeVisible();
  expect(screen.getByRole('button', { name: 'Let AI send' })).toBeDisabled();
  first.unmount();
  const second = show(state(undefined, { failed: true, retry }));
  expect(screen.getByRole('alert')).toHaveTextContent('Readiness could not be loaded.');
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(retry).toHaveBeenCalled();
  expect(screen.getByRole('button', { name: 'Let AI send' })).toBeDisabled();
  second.unmount();
  show(state(readiness({ articles: [article(1, 'closed')] })));
  expect(screen.getByText('No article is ready yet, so AI would send nothing.')).toBeVisible();
  expect(screen.getByRole('button', { name: 'Let AI send' })).toBeDisabled();
});

test('at Auto the sheet says what AI sent today and links the replies to check; lowering saves at once with Undo', async () => {
  const onSetSlot = vi.fn().mockResolvedValue(undefined);
  page({ settings: settings({ server, slots: [slot(), drafts('auto')] }), autoSend: state(readiness({ }, { level_anywhere: true, sent_today: 4, to_check: 2 })), onSetSlot });
  openSheet('Reply drafts');
  expect(screen.getByText('Sends replies its articles earned; drafts the rest.')).toBeVisible();
  expect(screen.getByText('Today 4 sent by AI')).toBeVisible();
  expect(screen.getByRole('link', { name: '2 to check' })).toHaveAttribute('href', '/?status=all&ai_to_check=true');
  await act(async () => { fireEvent.click(levels().getByRole('radio', { name: 'Suggest' })); });
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
  expect(onSetSlot).toHaveBeenLastCalledWith('draft', expect.objectContaining({ default_level: 'suggest' }));
  expect(await screen.findByText('Saved · AI no longer sends by itself')).toBeVisible();
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Undo' })); });
  expect(onSetSlot).toHaveBeenLastCalledWith('draft', expect.objectContaining({ default_level: 'auto', confirm_auto_send: true }));
});

test('at Auto with no article ready any more the sheet says AI sends nothing now', () => {
  page({ settings: settings({ server, slots: [slot(), drafts('auto')] }), autoSend: state(readiness({ articles: [article(1, 'closed')] })) });
  openSheet('Reply drafts');
  expect(screen.getByText('Sends nothing now: no article is ready.')).toBeVisible();
  expect(levels().getByRole('radio', { name: 'Auto' })).toBeChecked();
});

test('an agent sees the level and the replies to check, and changes nothing', () => {
  page({ isAdmin: false, settings: settings({ server, slots: [slot(), drafts('auto')] }), autoSend: state(readiness({ }, { level_anywhere: true, sent_today: 1, to_check: 3 })) });
  openSheet('Reply drafts');
  for (const name of ['Off', 'Suggest', 'Auto']) expect(levels().getByRole('radio', { name })).toBeDisabled();
  expect(screen.getByRole('link', { name: '3 to check' })).toBeVisible();
});

test('imported history locks Auto until its check on past conversations, said before any article reason', () => {
  page({ settings: settings({ server, slots: [slot(), drafts('suggest')] }), autoSend: state(readiness({
    workspace: { source: 'none', has_import: true, needed: 300, replay: null, drafts_model: 'claude-sonnet-5-5', history_used_up: false, resolved_to_recheck: 0, gate: 'closed', missing: ['replay'] } }, { locked_reason: 'workspace_not_ready' })) });
  openSheet('Reply drafts');
  expect(levels().getByRole('radio', { name: 'Auto' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Why Auto is locked' })).toHaveAccessibleDescription(/at least 300 of your past questions; Auto unlocks only if none is wrong/);
});

test('a check with wrong answers that used up the past conversations says how many more to resolve before checking again', () => {
  page({ settings: settings({ server, slots: [slot(), drafts('suggest')] }), autoSend: state(readiness({
    workspace: { source: 'replay', has_import: true, needed: 300, drafts_model: 'claude-sonnet-5-5', history_used_up: true, resolved_to_recheck: 249, gate: 'closed', missing: ['replay_wrong'],
      replay: { run_id: '00000000-0000-4000-8000-000000000999', model: 'claude-sonnet-5-5', judge_model: 'claude-haiku-5-5', finished_at: '2026-11-28T10:00:00Z', drafted: 312, sendable: 240, handed: 71,
        wrong: 1, needs_action: 4, needs_actions: false } } }, { locked_reason: 'workspace_not_ready' })) });
  openSheet('Reply drafts');
  expect(levels().getByRole('radio', { name: 'Auto' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Why Auto is locked' })).toHaveAccessibleDescription('The check found 1 wrong of 312 drafted. Check again when 249 more conversations are resolved.');
});

test('with past conversations used up, a check of too few with none wrong still locks Auto until more are resolved', () => {
  page({ settings: settings({ server, slots: [slot(), drafts('suggest')] }), autoSend: state(readiness({
    workspace: { source: 'replay', has_import: true, needed: 300, drafts_model: 'claude-sonnet-5-5', history_used_up: true, resolved_to_recheck: 50, gate: 'closed', missing: ['replay_too_few'],
      replay: { run_id: '00000000-0000-4000-8000-000000000999', model: 'claude-sonnet-5-5', judge_model: 'claude-haiku-5-5', finished_at: '2026-11-28T10:00:00Z', drafted: 250, sendable: 200, handed: 50,
        wrong: 0, needs_action: 0, needs_actions: false } } }, { locked_reason: 'workspace_not_ready' })) });
  openSheet('Reply drafts');
  expect(levels().getByRole('radio', { name: 'Auto' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Why Auto is locked' })).toHaveAccessibleDescription('Too few past conversations are left to check. Check again when 50 more conversations are resolved.');
});

test('the dialog shows the workspace check first: no imported history, or the passed check with its numbers', () => {
  const { unmount } = render(<AutoSendDialog autoSend={state(readiness())} onClose={vi.fn()} onConfirm={vi.fn()} />);
  expect(screen.getByText('No imported history')).toBeVisible();
  expect(screen.getByText('Each article earns it on its own.')).toBeVisible();
  expect(screen.getByText(/Wrong starts its articles over\./)).toBeVisible();
  unmount();
  render(<AutoSendDialog timezone="UTC" autoSend={state(readiness({ workspace: { source: 'replay', has_import: true, needed: 300, gate: 'open', missing: [], drafts_model: 'claude-sonnet-5-5', history_used_up: false, resolved_to_recheck: 0,
    replay: { run_id: '00000000-0000-4000-8000-000000000999', model: 'claude-sonnet-5-5', judge_model: 'claude-haiku-5-5', finished_at: '2026-11-28T10:00:00Z', drafted: 312, sendable: 240, handed: 72, wrong: 0, needs_action: 4, needs_actions: false } } }))}
    onClose={vi.fn()} onConfirm={vi.fn()} />);
  expect(screen.getByText('Checked on 312 past questions: 0 wrong')).toBeVisible();
  expect(screen.getByText('On claude-sonnet-5-5, Nov 28')).toBeVisible();
  expect(screen.getByText(/312 drafted/).closest('.gate-nums')).toHaveTextContent('312 drafted · 240 sendable as written · 72 handed to a person · 0 wrong');
});

test('a refusal because the workspace check no longer passes says so in the dialog', async () => {
  const onConfirm = vi.fn().mockRejectedValue(new ConflictError('x', { code: 'workspace_not_ready' }));
  render(<AutoSendDialog autoSend={state(readiness())} onClose={vi.fn()} onConfirm={onConfirm} />);
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Let AI send' })); });
  expect(screen.getByRole('alert')).toHaveTextContent('The workspace check no longer passes, so AI would send nothing.');
});

test('a server without a public address locks Auto second, with how to fix it, and the readiness list says why', () => {
  page({ settings: settings({ server, slots: [slot(), drafts('suggest')] }), autoSend: state(readiness({}, { locked_reason: 'feedback_link' })) });
  openSheet('Reply drafts');
  expect(levels().getByRole('radio', { name: 'Auto' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Why Auto is locked' })).toHaveAccessibleDescription(/This server has no public address set: ask whoever runs it\./);
});

test('Auto kept while drafts moved to a model the check did not run on says AI sends nothing now', () => {
  page({ settings: settings({ server, slots: [slot(), drafts('auto')] }), autoSend: state(readiness({ workspace: { source: 'replay', has_import: true, needed: 300,
    replay: { run_id: '00000000-0000-4000-8000-000000000999', model: 'claude-sonnet-5-0', judge_model: 'claude-haiku-5-5', finished_at: '2026-11-28T10:00:00Z', drafted: 312, sendable: 240, handed: 72, wrong: 0,
      needs_action: 4, needs_actions: false }, drafts_model: 'claude-sonnet-5-5', history_used_up: false, resolved_to_recheck: 0, gate: 'closed', missing: ['replay_model'] } })) });
  openSheet('Reply drafts');
  expect(screen.getByText('Sends nothing now: drafts use a model not yet checked.')).toBeVisible();
  expect(levels().getByRole('radio', { name: 'Auto' })).toBeChecked();
});
