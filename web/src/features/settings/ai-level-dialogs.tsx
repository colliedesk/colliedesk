import { useState } from 'react';
import type { AISettings, AISlot } from '../../api/ai';
import { InvalidRequestError } from '../../api/client';
import { Dialog as SharedDialog } from '../../ui/dialog';
import { HelpTip } from '../../ui/help-tip';
import { formatMonthDay } from '../../lib/format-date';
import { readyArticles } from './auto-send-state';
import { GateNumbers } from './ai-draft-readiness';
import type { AutoAnswerReadiness } from '../../api/auto-answer';
import type { AutoSendState } from './auto-send-state';
import { aiMessages as m } from './ai-messages';
import './ai-settings.css';

// The dialogs that ask before an AI feature does more by itself, shared by Settings → Built-in AI and a
// channel's AI tab: the same words wherever the level is raised.

// money writes micro-dollars as dollars and cents.
export const money = (micro: number) => `$${(micro / 1e6).toFixed(2)}`;

export type Part = AISlot['auto_parts'][number];
export const parts: Part[] = ['tags', 'priority', 'assignee'];
const partList = (list: Part[]) => list.map((part) => m.autoPartLower[part]).join(' and ').replace(/ and (?=.* and )/g, ', ');

export function AIDialog(props: Omit<Parameters<typeof SharedDialog>[0], 'closeLabel'>) {
  return <SharedDialog {...props} closeLabel={m.close} className="ai-dialog" />;
}

export function AutoTriageDialog({ slot, onClose, onTurnOn }: { slot: AISlot; onClose: () => void; onTurnOn: () => void }) {
  const chosen = slot.auto_parts.length > 0 ? slot.auto_parts : (['tags', 'priority'] as Part[]);
  return (
    <AIDialog title={m.autoConfirmTitle} help={m.autoConfirmLead(partList(chosen))} onClose={onClose} onSubmit={onTurnOn}
      footer={<><button type="button" className="ghost" onClick={onClose}>{m.cancel}</button><button type="submit" className="primary-action" autoFocus>{m.autoConfirmOn}</button></>}>
      <ul className="ai-facts">{m.autoConfirmFacts.map((fact) => <li key={fact}>{fact}</li>)}</ul>
    </AIDialog>
  );
}

export function AutoDraftDialog({ slot, settings, onClose, onTurnOn }: { slot: AISlot; settings: AISettings; onClose: () => void; onTurnOn: () => void }) {
  const estimate = settings.auto_draft_estimate;
  const perDay = settings.automatic.draft_per_day;
  const server = slot.source === 'server';
  const each = estimate.draft_cost_micro_usd;
  const allowance = settings.allowance;
  const provider = settings.providers.find((item) => item.id === slot.provider_id);
  const half = allowance ? Math.floor(allowance.limit_micro_usd / 2) : null;
  return (
    <AIDialog title={m.autoDraftConfirmTitle} help={m.autoDraftConfirmLead} onClose={onClose} onSubmit={onTurnOn}
      footer={<><button type="button" className="ghost" onClick={onClose}>{m.cancel}</button><button type="submit" className="primary-action" autoFocus>{m.autoConfirmOn}</button></>}>
      <dl className="ai-estimate">
        <div><dt>{m.estLast30}</dt><dd>{m.estMessages(estimate.customer_messages)}</dd></div>
        {each !== null && <div><dt>{m.estAbout}</dt><dd>{m.estMonth(money(each * estimate.customer_messages), money(each))}</dd></div>}
        {server && allowance && <div><dt>{m.estPlan}</dt><dd>{m.estPlanMonth(money(allowance.limit_micro_usd))}</dd></div>}
        {!server && <div><dt>{m.estAtMost}</dt><dd>{m.estAtMostDay(perDay)}</dd></div>}
      </dl>
      {server && half !== null ? <p className="ai-estimate-note"><b>{m.estHalf(money(half), each ? Math.floor(half / each) : null)}</b>{m.estHalfRest}</p>
        : !server && <p className="ai-estimate-note"><b>{m.estByo(provider?.label ?? '')}</b>{m.estByoRest}</p>}
      <ul className="ai-facts">{m.autoDraftFacts(perDay).map((fact) => <li key={fact}>{fact}</li>)}</ul>
      <p><a href="https://github.com/colliedesk/colliedesk/blob/main/docs/user/ai.md#write-a-draft-when-a-customer-writes" target="_blank" rel="noopener noreferrer">{m.estHow}</a></p>
    </AIDialog>
  );
}

// sendRefusal says why the server did not let AI send: in this dialog's words for the two refusals it can fix or explain,
// otherwise the server's own sentence.
function sendRefusal(error: unknown) {
  const code = error instanceof InvalidRequestError ? error.detail?.code : undefined;
  if (code === 'confirm_needed') return m.autoSend.confirmNeeded;
  if (code === 'gate_closed') return m.autoSend.gateClosed;
  if (code === 'workspace_not_ready') return m.autoSend.workspaceNotReady;
  if (code === 'sender_check_missing') return m.autoLockedSender;
  if (code === 'feedback_link') return m.autoLockedFeedback;
  return error instanceof InvalidRequestError ? error.message : m.actionFailed;
}

// AutoSendDialog asks before reply drafts go to Auto, the one level that emails customers: which articles are ready,
// how a reply waits, who checks it, and what changes from now on. Cancel takes the focus first. channel names the
// channel when it is that channel's own level. onConfirm resolves once the server took it.
export function AutoSendDialog({ autoSend, channel, timezone = 'UTC', onClose, onConfirm }: { autoSend?: AutoSendState; channel?: string; timezone?: string; onClose: () => void;
  onConfirm: () => Promise<unknown> }) {
  const t = m.autoSend;
  const [all, setAll] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  const ready = readyArticles(autoSend?.readiness);
  const shown = all ? ready : ready.slice(0, 3);
  const confirm = async () => {
    if (saving || ready.length === 0) return;
    setSaving(true);
    setError(undefined);
    try {
      await onConfirm();
      onClose();
    } catch (refused) {
      setError(sendRefusal(refused));
    } finally {
      setSaving(false);
    }
  };
  let list;
  if (!autoSend || autoSend.loading) list = <p className="muted-copy" role="status">{t.loading}</p>;
  else if (autoSend.failed || !autoSend.readiness) {
    list = <p role="alert" className="error-copy">{t.failed} <button type="button" className="link-button" onClick={autoSend.retry}>{t.tryAgain}</button></p>;
  } else if (ready.length === 0) list = <p data-quiet="state">{t.none}</p>;
  else {
    list = <div className="ai-send-ready"><p className="ai-send-ready-head">{t.readyNow(ready.length)}</p>
      <ul className="gate-list">{shown.map((article) => <li key={article.id} data-gate="open">{article.title}</li>)}</ul>
      {!all && ready.length > 3 && <button type="button" className="link-button" onClick={() => setAll(true)}>{t.more(ready.length - 3)}</button>}</div>;
  }
  return (
    <AIDialog alert title={channel ? t.titleOn(channel) : t.title} help={t.lead} onClose={onClose} onSubmit={() => void confirm()}
      footer={<><button type="button" className="ghost" autoFocus disabled={saving} onClick={onClose}>{m.cancel}</button>
        <button type="submit" className="primary-action" disabled={saving || ready.length === 0}>{saving ? t.saving : t.confirm}</button></>}>
      {autoSend?.readiness && <WorkspaceCheck workspace={autoSend.readiness.workspace} timezone={timezone} readsRows={autoSend.readsRows ?? false} />}
      {list}
      <ul className="ai-facts">{t.facts.map((fact) => <li key={fact}>{fact}</li>)}
        <li>{t.factSender} <HelpTip label={t.tipLabel} text={t.tip} /></li></ul>
      <p data-quiet="consequence" className="ai-send-consequence">{t.consequence}</p>
      {error && <p role="alert" className="error-copy">{error}</p>}
    </AIDialog>
  );
}

// WorkspaceCheck is the workspace's check, said first in the dialog: the admin sees the result before AI sends. The
// dialog opens only while Auto is not locked, so it has passed (or the workspace has no imported history to check).
function WorkspaceCheck({ workspace, timezone, readsRows }: { workspace: AutoAnswerReadiness['workspace']; timezone: string; readsRows: boolean }) {
  const t = m.autoSend;
  const replay = workspace.replay;
  if (workspace.source === 'replay' && replay) {
    return <div className="auto-ws"><p><b>{t.wsChecked(replay.drafted)}</b></p>
      <p className="gate-state">{m.draftReadiness.wsOn(replay.model, replay.finished_at ? formatMonthDay(replay.finished_at, timezone) : '')}</p>
      <p><GateNumbers replay={replay} readsRows={readsRows} /></p></div>;
  }
  return <div className="auto-ws"><p><b>{t.wsNone}</b></p><p className="gate-state">{t.wsNoneRest}</p></div>;
}
