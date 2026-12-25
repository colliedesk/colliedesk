import { useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ConflictError } from '../../api/client';
import { formatDate, formatShortDate, stampTitle } from '../../lib/format-date';
import { useMinuteNow } from '../../lib/use-now';
import { useHolds } from '../../lib/permissions-context';
import { aiDraftApi, heldAutoSend, writing } from './ai-draft-api';
import type { AIDraft } from './ai-draft-api';
import type { DraftUse } from './ai-draft-panel';
import { SettingsWay } from './ai-failure';
import { chooseProcedureIn, HandOff, ProcedureLine } from './ai-draft-procedure';
import { AISources } from './ai-sources';
import { AILookups, lookedFlag, otherWarnings, warningTexts, WriterWarning } from './ai-draft-lookups';
import { useWaitedDraft } from './use-waited-draft';
import './ai-draft.css';

// Strings of the automatic draft card; it is in the AI draft chunk, so they live there.
const text = {
  label: 'Automatic AI draft',
  drafting: 'AI is drafting a reply',
  draftingTo: (who: string, at: string) => ` to ${who}’s message of ${at}.`,
  draftingRest: ' Reply yourself if you like; the draft waits here.',
  wroteAgain: (who: string, at: string) => `${who} wrote again at ${at}.`,
  wroteAgainRest: ' A new draft that answers both messages is coming.',
  draftFor: (who: string, at: string) => `Draft for ${who}’s message of ${at}`,
  team: 'Written automatically · your team sees it',
  overText: 'Your reply box has text, so nothing was replaced.',
  neverSends: 'Check it, then send it yourself.',
  // AI holds a reply to send by itself (Auto, #281): when it goes, Stop, and what stopped it.
  sendsAt: (at: string) => `AI sends this at ${at}`,
  inMinutes: (n: number) => (n < 1 ? 'in less than a minute' : `in ${n} min`),
  willSend: (at: string) => `AI will send this reply at ${at} unless someone stops it.`,
  stopToEdit: 'Stop it to edit or send it yourself.',
  stop: 'Stop',
  stopLabel: 'Stop AI sending this reply',
  stopping: 'Stopping…',
  stoppedBy: (name: string) => `Stopped by ${name}.`,
  stoppedRest: ' The draft is yours to edit or send.',
  notSent: 'AI did not send this:',
  notSentWhy: { switched_off: ' Auto was turned off.', gate_closed: ' an article it cites is no longer ready.', trial_limit: ' the trial’s daily limit is reached.',
    looked_up: ' it looked up customer data, so a person sends it.',
    procedure: ' it follows a procedure, so a person sends it.', procedure_pick_failed: ' it could not choose a procedure.',
    not_public: ' an article it cites is no longer public.', send_failed: ' the reply could not be sent.',
    workspace_not_ready: ' the workspace check no longer passes.',
    synced_from_freshdesk: ' this conversation is kept in sync with Freshdesk, so replies go out from Freshdesk until your team switches.' } as Record<string, string | undefined>,
  seeReadiness: 'See readiness',
  alreadySent: (at: string) => `AI already sent this reply at ${at}.`,
  alreadySentRest: ' Reply again to correct it.',
  reply: 'Reply',
  stopFailed: 'The reply could not be stopped. Try again.',
  usedNotSent: 'In your reply box. AI will not send it.',
  discard: 'Discard',
  useDraft: 'Use draft',
  insertBelow: 'Insert below',
  replace: 'Replace my text',
  noReply: 'No reply needed',
  noReplyRest: ', AI thinks. The draft is here if you want it.',
  showDraft: 'Show draft',
  hide: 'Hide',
  pausedDay: (until: string) => `Automatic drafts are paused until ${until}:`,
  pausedDayRest: ' today’s are used.',
  stillWorks: ' Draft with AI below still works.',
  pausedMonth: (until: string) => `Automatic drafts are paused until ${until}:`,
  pausedMonthRest: ' they used their half of this month’s included AI.',
  capped: 'No automatic draft for this message:',
  cappedRest: ' this conversation had 5 in 24 hours.',
  failed: 'The automatic draft failed:',
  failedWhy: (code: string | null) => failures[code ?? ''] ?? 'the AI provider did not answer.',
  failedNext: ' Reply yourself, or use Draft with AI.',
  tryAgain: 'Try again',
  dismiss: 'Dismiss',
  used: 'In your reply box. Edit it there, then send it.',
  missing: 'Not found by AI:',
  customer: 'the customer',
};

const failures: Record<string, string> = {
  auth: 'the AI provider refused its key.',
  quota_exhausted: 'the AI provider account is out of credit.',
  ai_allowance_reached: 'this month’s included AI is used up.',
  refused: 'the model declined to write this reply.',
  too_long: 'the draft ran past its length.',
  empty_answer: 'the model returned no reply.',
};

// Stopped because it was no longer wanted: nothing to show.
const quiet = ['answered', 'cancelled', 'automation_off', 'conversation_closed', 'feature_off', 'restored', 'superseded'];

interface AutoDraftCardProps {
  conversationId: string;
  customerName?: string;
  timezone: string;
  // Whether the reply box holds text: then the draft goes below it or replaces it, never by itself.
  hasText: boolean;
  canManage?: boolean;
  // Changes when a new customer message arrives, so the card asks again.
  latestCustomerMessage?: string;
  onUse: (draftText: string, use: DraftUse, draftId: string, warnings: string[]) => void;
  // Opens Draft with AI, where the draft Try again asks for is written.
  onTryAgain?: () => void;
}

function nextUTCMidnight(at: string) {
  const day = new Date(at);
  return new Date(Date.UTC(day.getUTCFullYear(), day.getUTCMonth(), day.getUTCDate() + 1)).toISOString();
}

function nextUTCMonth(at: string) {
  const day = new Date(at);
  return new Date(Date.UTC(day.getUTCFullYear(), day.getUTCMonth() + 1, 1)).toISOString();
}

// AutoDraftCard is the draft AI wrote by itself for the customer's newest message, above the reply box
// for everyone on the team. It never goes into the box by itself and is never sent: a person uses it,
// below their text or in its place, or discards it.
export function AutoDraftCard({ conversationId, customerName, timezone, hasText, canManage = false, latestCustomerMessage, onUse, onTryAgain }: AutoDraftCardProps) {
  const client = useQueryClient();
  const key = ['ai-drafts', conversationId];
  // The held request for the draft being written failed: then the list asks instead.
  const [waitFailed, setWaitFailed] = useState(false);
  const list = useQuery({ queryKey: key, queryFn: () => aiDraftApi.list(conversationId),
    refetchInterval: (query) => {
      if (query.state.status === 'error') return false;
      const items = query.state.data?.items ?? [];
      // A held reply: ask again 2 s after it is due (it went, or the reason it did not), and every 10 s meanwhile.
      const held = items.find((item) => item.automatic && heldAutoSend(item));
      if (held?.auto_send_at) return Math.max(1_000, Math.min(10_000, Date.parse(held.auto_send_at) + 2_000 - Date.now()));
      return waitFailed && items.some((item) => item.automatic && writing(item)) ? 10_000 : false;
    } });
  // A new customer message may have queued a new draft, or replaced the one shown.
  useEffect(() => {
    if (latestCustomerMessage) void client.invalidateQueries({ queryKey: ['ai-drafts', conversationId] });
  }, [latestCustomerMessage, conversationId, client]);
  const discard = useMutation({ mutationFn: (draft: AIDraft) => aiDraftApi.discard(conversationId, draft.id),
    onSuccess: () => void client.invalidateQueries({ queryKey: key }) });
  // Try again asks for a draft as a person would (Draft with AI shows it); a failure can be put away.
  const again = useMutation({ mutationFn: () => aiDraftApi.create(conversationId, ''),
    onSuccess: () => { void client.invalidateQueries({ queryKey: key }); onTryAgain?.(); } });
  const [hidden, setHidden] = useState<string[]>([]);
  const automatic = (list.data?.items ?? []).filter((item) => item.automatic);
  const latest = automatic[0];
  // One request waits for the draft being written and shows it the moment it ends. A running one first:
  // one the customer's next message queued behind it waits a minute for more before it starts.
  const waiting = automatic.find((item) => item.status === 'running') ?? automatic.find((item) => writing(item));
  const waited = useWaitedDraft(conversationId, waiting?.id, waiting, { retryAfter: 10_000 });
  // Set while rendering, as the list's own check above reads it: React renders again at once.
  if (waitFailed !== waited.isError) setWaitFailed(waited.isError);
  // Ended: the list is read once more, as the drafts it replaced changed too. (After the hook's own effect,
  // which has put the draft in the list, so it shows at once.)
  const settled = waited.data && !writing(waited.data) ? waited.data.id : undefined;
  useEffect(() => {
    if (settled) void client.invalidateQueries({ queryKey: ['ai-drafts', conversationId] });
  }, [settled, conversationId, client]);
  // A ready draft nobody used stays until a newer one is written; a newer one that never is (a limit,
  // a failure) says so above it.
  const ready = automatic.find((item) => item.status === 'ready' && item.outcome === null && item.text);
  if (!latest) return null;
  const who = customerName || text.customer;
  // What stopped AI sending the ready draft, said once above it.
  const stoppedNote = ready && ready.auto_send_stopped_at ? <StoppedNote draft={ready} /> : undefined;
  // "Choose one" opens Draft with AI on the Procedure field.
  const choose = onTryAgain && (() => { chooseProcedureIn(conversationId); onTryAgain(); });
  const card = (note?: ReactNode) => ready && heldAutoSend(ready) ? <HeldAutoDraft key={ready.id} draft={ready} title={text.draftFor(who, formatShortDate(ready.created_at, timezone))}
    timezone={timezone} note={note} onStopped={() => void client.invalidateQueries({ queryKey: key })}
    onUse={() => onUse(ready.text ?? '', hasText ? 'below' : 'replace', ready.id, warningTexts(ready))}
    onDiscard={() => discard.mutate(ready)} /> : ready && <ReadyAutoDraft key={ready.id} draft={ready} title={text.draftFor(who, formatShortDate(ready.created_at, timezone))} hasText={hasText}
    busy={discard.isPending} canManage={canManage} onChoose={choose} note={<>{stoppedNote}{note}</>} onDiscard={() => discard.mutate(ready)} onUse={(how) => onUse(ready.text ?? '', how, ready.id, warningTexts(ready))} />;
  if (latest === ready || hidden.includes(latest.id)) return card() || null;
  // With a draft to use, the notice about the newer message is a line in its card, not a box of its own.
  return ready ? card(notice(latest)) : notice(latest);

  function notice(draft: AIDraft) {
    const at = formatShortDate(draft.created_at, timezone);
    if (writing(draft)) {
      return (
        <div className="ai-auto-draft ai-auto-draft-strip" role="status">
          <span className="ai-draft-pulse" aria-hidden="true" />
          {ready ? <span><b>{text.wroteAgain(who, at)}</b>{text.wroteAgainRest}</span>
            : <span><b>{text.drafting}</b>{text.draftingTo(who, at)}<span className="ai-long">{text.draftingRest}</span></span>}
        </div>
      );
    }
    const code = draft.error_code;
    if ((draft.status !== 'failed' && draft.status !== 'cancelled') || code === null || quiet.includes(code)) return null;
    if (code === 'draft_limit' || code === 'automatic_limit') {
      return <div className="ai-auto-draft ai-auto-draft-strip note" role="status"><span><b>{text.pausedDay(formatDate(nextUTCMidnight(draft.created_at), timezone))}</b>{text.pausedDayRest}<span className="ai-auto-draft-rest">{text.stillWorks}</span></span></div>;
    }
    if (code === 'allowance_reserved') {
      return <div className="ai-auto-draft ai-auto-draft-strip note" role="status"><span><b>{text.pausedMonth(formatDate(nextUTCMonth(draft.created_at), timezone))}</b>{text.pausedMonthRest}<span className="ai-auto-draft-rest">{text.stillWorks}</span></span></div>;
    }
    if (code === 'conversation_cap') {
      return <div className="ai-auto-draft ai-auto-draft-strip note" role="status"><span><b>{text.capped}</b>{text.cappedRest}<span className="ai-auto-draft-rest">{text.stillWorks}</span></span></div>;
    }
    return (
      <div className="ai-auto-draft ai-auto-draft-strip danger" role="alert">
        <span><b>{text.failed}</b> {text.failedWhy(code)}{text.failedNext}</span>
        <span className="ai-auto-draft-acts"><SettingsWay code={code} canManage={canManage} />
          <button type="button" disabled={again.isPending} onClick={() => { setHidden((list) => [...list, draft.id]); again.mutate(); }}>{text.tryAgain}</button>
          <button type="button" className="ghost" onClick={() => setHidden((list) => [...list, draft.id])}>{text.dismiss}</button></span>
      </div>
    );
  }
}

// After a person puts it in the reply box, the card says so instead of offering it again.
function UsedNote() {
  return <div className="ai-auto-draft ai-auto-draft-strip" role="status"><span className="ai-chip" aria-hidden="true">AI</span><span>{text.used}</span></div>;
}

// A short screen (a laptop at 720 pixels) or a phone (44 rem wide, whatever its height) keeps the conversation
// in view: the draft starts folded.
const shortScreen = () => typeof window !== 'undefined' && typeof window.matchMedia === 'function' && window.matchMedia('(max-height: 800px), (max-width: 44rem)').matches;

function ReadyAutoDraft({ draft, title, hasText, busy, canManage, note, onDiscard, onUse, onChoose }: { draft: AIDraft; title: string; hasText: boolean; busy: boolean; canManage: boolean;
  note?: ReactNode; onDiscard: () => void; onUse: (how: DraftUse) => void; onChoose?: () => void }) {
  // A draft the model thinks needs no reply starts folded, and so does any draft on a short screen or a phone;
  // Show draft opens it, Hide folds it again.
  const [shown, setShown] = useState(() => draft.reply_needed !== false && !shortScreen());
  const [used, setUsed] = useState(false);
  // Show draft and Hide replace each other: focus moves to the one that took the other's place.
  const toggled = useRef(false);
  const showButton = useRef<HTMLButtonElement>(null);
  const hideButton = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!toggled.current) return;
    (shown ? hideButton : showButton).current?.focus();
  }, [shown]);
  const toggle = (open: boolean) => { toggled.current = true; setShown(open); };
  if (used) return <UsedNote />;
  const use = (how: DraftUse) => { setUsed(true); onUse(how); };
  const useButtons = hasText ? <><button type="button" onClick={() => use('below')}>{text.insertBelow}</button>
    <button type="button" className="primary-action" onClick={() => use('replace')}>{text.replace}</button></>
    : <button type="button" className="primary-action" onClick={() => use('replace')}>{text.useDraft}</button>;
  if (!shown) {
    const noReply = draft.reply_needed === false;
    const flag = lookedFlag(draft);
    return (
      <section className="ai-auto-draft ai-auto-draft-strip" aria-label={text.label}>
        {flag?.node}
        {note}
        <span className="ai-chip" aria-hidden="true">AI</span>
        {noReply ? <span><b>{text.noReply}</b>{text.noReplyRest}</span> : <span><b>{title}</b></span>}
        <span className="ai-auto-draft-acts"><button type="button" className="ghost" disabled={busy} onClick={onDiscard}>{text.discard}</button>
          <button type="button" ref={showButton} aria-expanded={false} onClick={() => toggle(true)}>{text.showDraft}</button>{!noReply && !flag?.hideUse && useButtons}</span>
      </section>
    );
  }
  const warnings = otherWarnings(draft);
  return (
    <section className="ai-auto-draft" aria-label={text.label}>
      {note}
      <div className="ai-auto-draft-head"><span className="ai-chip" aria-hidden="true">AI</span><b>{title}</b>
        <span className="muted-copy">{hasText ? text.overText : text.team}</span>
        <button type="button" ref={hideButton} className="ghost ai-auto-draft-hide" aria-expanded={true} onClick={() => toggle(false)}>{text.hide}</button></div>
      {warnings.length > 0 && <p className="ai-draft-check" role="alert">{warnings.map((warning) => warning.value).join(', ')}</p>}
      <WriterWarning draft={draft} />
      <HandOff draft={draft} />
      <ProcedureLine draft={draft} onChoose={onChoose} />
      <p className="ai-auto-draft-text" tabIndex={0}>{draft.text}</p>
      {draft.missing_info && <p className="ai-draft-missing"><strong>{text.missing}</strong> {draft.missing_info}</p>}
      <AISources sources={draft.sources} />
      <AILookups draft={draft} canManage={canManage} />
      <div className="ai-auto-draft-row">
        <span className="muted-copy ai-long">{text.neverSends}</span>
        <button type="button" className="ghost" disabled={busy} onClick={onDiscard}>{text.discard}</button>
        {useButtons}
      </div>
    </section>
  );
}


// StoppedNote says what stopped AI sending a reply it held: Stop names the person; Auto turned off, a closed gate or the
// trial's limit say why. A person's reply, a newer customer message and a closed conversation have their own lines.
function StoppedNote({ draft }: { draft: AIDraft }) {
  const reason = draft.auto_send_stopped_reason;
  const readsSettings = useHolds()('ai_settings:read');
  if (reason === 'stopped') return <p className="ai-auto-draft-said" role="status"><b>{text.stoppedBy(draft.auto_send_stopped_by_name ?? text.customer)}</b>{text.stoppedRest}</p>;
  const why = reason ? text.notSentWhy[reason] : undefined;
  return why ? <p className="ai-auto-draft-said" role="status"><b>{text.notSent}</b>{why}
    {reason === 'workspace_not_ready' && readsSettings && <> <a href="/settings/ai">{text.seeReadiness}</a></>}</p> : null;
}

// HeldAutoDraft is a reply AI sends by itself when its hold ends: the time it goes (in whole minutes, nothing ticks
// each second), the reply in full (never folded: it goes out), and Stop. Use draft and Discard stop it first; a Stop
// that comes after the send says the reply went and offers to reply again.
function HeldAutoDraft({ draft, title, timezone, note, onStopped, onUse, onDiscard }: { draft: AIDraft; title: string; timezone: string; note?: ReactNode;
  onStopped: () => void; onUse: () => void; onDiscard: () => void }) {
  const now = useMinuteNow();
  const at = draft.auto_send_at ?? draft.created_at;
  const time = formatShortDate(at, timezone, now);
  const minutes = Math.max(0, Math.floor((Date.parse(at) - now.getTime()) / 60_000));
  const [pressed, setPressed] = useState<'stop' | 'use' | 'discard'>();
  const [failed, setFailed] = useState<'sent' | 'error'>();
  const [used, setUsed] = useState(false);
  const stop = async (how: 'stop' | 'use' | 'discard') => {
    if (pressed) return;
    setPressed(how);
    setFailed(undefined);
    try {
      await aiDraftApi.stopAutoSend(draft.conversation_id, draft.id, how === 'stop' ? 'stopped' : 'used_or_discarded');
      if (how === 'use') { setUsed(true); onUse(); }
      if (how === 'discard') onDiscard();
      else onStopped();
    } catch (error) {
      setFailed(error instanceof ConflictError && error.detail?.code === 'already_sent' ? 'sent' : 'error');
      if (error instanceof ConflictError) onStopped();
    } finally {
      setPressed(undefined);
    }
  };
  const reply = () => window.dispatchEvent(new CustomEvent('colliedesk:insert-reply', { detail: { text: '' } }));
  if (used) return <div className="ai-auto-draft ai-auto-draft-strip" role="status"><span className="ai-chip" aria-hidden="true">AI</span><span>{text.usedNotSent}</span></div>;
  if (failed === 'sent') {
    return <div className="ai-auto-draft ai-auto-draft-strip" role="alert"><span><b>{text.alreadySent(time)}</b>{text.alreadySentRest}</span>
      <span className="ai-auto-draft-acts"><button type="button" onClick={reply}>{text.reply}</button></span></div>;
  }
  const busy = pressed !== undefined;
  return (
    <section className="ai-auto-draft ai-auto-draft-hold" aria-label={text.label}>
      {note}
      <span className="sr-only" role="status">{text.willSend(time)}</span>
      <div className="ai-auto-draft-head"><span className="ai-chip" aria-hidden="true">AI</span><b title={stampTitle(at, timezone)}>{text.sendsAt(time)}</b>
        <span className="muted-copy" role="timer" aria-live="off">{text.inMinutes(minutes)}</span></div>
      <p className="ai-auto-draft-title">{title}</p>
      {draft.warnings.length > 0 && <p className="ai-draft-check" role="alert">{draft.warnings.map((warning) => warning.value).join(', ')}</p>}
      <ProcedureLine draft={draft} />
      <p className="ai-auto-draft-text" tabIndex={0}>{draft.text}</p>
      {draft.missing_info && <p className="ai-draft-missing"><strong>{text.missing}</strong> {draft.missing_info}</p>}
      <AISources sources={draft.sources} />
      {failed === 'error' && <p className="ai-auto-draft-said" role="alert">{text.stopFailed} <button type="button" className="link-button" onClick={() => void stop('stop')}>{text.tryAgain}</button></p>}
      <div className="ai-auto-draft-row">
        <span className="muted-copy">{text.stopToEdit}</span>
        <button type="button" className="ghost" disabled={busy} onClick={() => void stop('discard')}>{pressed === 'discard' ? text.stopping : text.discard}</button>
        <button type="button" disabled={busy} onClick={() => void stop('use')}>{pressed === 'use' ? text.stopping : text.useDraft}</button>
        <button type="button" className="ai-auto-draft-stop" aria-label={text.stopLabel} disabled={busy} onClick={() => void stop('stop')}>{pressed === 'stop' ? text.stopping : text.stop}</button>
      </div>
    </section>
  );
}
