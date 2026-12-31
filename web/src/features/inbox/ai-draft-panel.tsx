import { useEffect, useRef, useState } from 'react';
import type { KeyboardEvent as ReactKeyboardEvent } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { aiDraftApi, writing } from './ai-draft-api';
import type { AIDraft } from './ai-draft-api';
import { aiDraftMessages as text } from './ai-draft-messages';
import { SparklesIcon, XIcon } from '../../ui/icons';
import { AISources } from './ai-sources';
import { AILookups, askingNow, otherWarnings, warningTexts, WriterWarning } from './ai-draft-lookups';
import { refusalCode, SettingsWay } from './ai-failure';
import { choiceOf, createDraft, HandOff, ProcedureLine, ProcedureSelect, useLiveProcedures, useProcedureWish } from './ai-draft-procedure';
import type { ProcedureChoice } from './ai-draft-procedure';
import { useWaitedDraft } from './use-waited-draft';
import './ai-draft.css';

export type DraftUse = 'replace' | 'below';

// While a draft is written, how long each read waits: a lookup shows at most this many seconds late.
const lookupsEvery = 2;

interface AIDraftPanelProps {
  conversationId: string;
  // The person's own drafts are theirs to pick up again; a teammate's are not shown.
  agentId?: string;
  // Whether the reply box holds text: then the draft can replace it or go below it.
  hasText: boolean;
  // An admin is offered Settings → Built-in AI when a draft fails for a setting; others are told to ask one.
  canManage?: boolean;
  // Told whether a draft is being written, so the button that opens the panel can say so.
  onWriting?: (writing: boolean) => void;
  onUse: (draftText: string, use: DraftUse, draftId: string, warnings: string[]) => void;
  onClose: () => void;
}

// The newest draft of this person that is still being written or waits for a decision.
function openDraft(drafts: AIDraft[] | undefined, agentId?: string) {
  // A written draft (left by an agent token) has its own card above the reply box.
  return drafts?.find((draft) => draft.source === 'ai' && draft.requested_by_agent_id === agentId && (writing(draft) || (draft.status === 'ready' && draft.outcome === null)));
}

// DraftStatus says on the closed panel's button that the person's draft is being written or is ready,
// after the conversation is on screen (the chunk loads after it; nothing waits for this read).
export function DraftStatus({ conversationId, agentId }: { conversationId: string; agentId?: string }) {
  const list = useQuery({ queryKey: ['ai-drafts', conversationId], queryFn: () => aiDraftApi.list(conversationId),
    refetchInterval: (query) => (query.state.status !== 'error' && openDraft(query.state.data?.items, agentId) && writing(openDraft(query.state.data?.items, agentId)) ? 5000 : false) });
  const found = openDraft(list.data?.items, agentId);
  if (!found) return null;
  return <span className="ai-draft-badge" role="status"><span className="sr-only">, </span>{writing(found) ? text.badgeWriting : text.badgeReady}</span>;
}

// AIDraftPanel asks for an AI draft of a reply and shows it when ready: the text, what it is missing,
// what to check before sending, and its sources. It never sends; the person puts the text in the box.
export function AIDraftPanel({ conversationId, agentId, hasText, canManage = false, onUse, onClose, onWriting }: AIDraftPanelProps) {
  const client = useQueryClient();
  const list = useQuery({ queryKey: ['ai-drafts', conversationId], queryFn: () => aiDraftApi.list(conversationId) });
  const [activeId, setActiveId] = useState<string>();
  const [asking, setAsking] = useState(false);
  const [prompt, setPrompt] = useState('');
  const found = openDraft(list.data?.items, agentId);
  const id = asking ? undefined : activeId ?? found?.id;
  const initial = list.data?.items.find((draft) => draft.id === id);
  const current = useWaitedDraft(conversationId, id, initial, { wait: lookupsEvery });
  const draft = id ? current.data : undefined;
  const busyWriting = writing(draft);
  useEffect(() => { onWriting?.(busyWriting); }, [busyWriting, onWriting]);
  useEffect(() => () => onWriting?.(false), [onWriting]);
  // The procedure the next draft follows; the field shows once a procedure is live.
  const [choice, setChoice] = useState<ProcedureChoice>('');
  const wantProcedure = useRef(false);
  const [focusTick, setFocusTick] = useState(0);
  const showForm = !id && !list.isPending;
  const procedures = useLiveProcedures(showForm);
  const ask = useMutation({
    mutationFn: ({ request, procedure }: { request: string; procedure: ProcedureChoice }) => createDraft(conversationId, request.trim(), procedure),
    onError: (error) => {
      if (refusalCode(error) !== 'procedure_not_live') return;
      setChoice('');
      // From "Try again" there is no field to pick another in: the form opens with what the refusal says.
      setActiveId(undefined);
      setAsking(true);
      void procedures.refetch();
    },
    onSuccess: (created) => {
      client.setQueryData(['ai-draft', conversationId, created.id], created);
      setActiveId(created.id);
      setAsking(false);
      void client.invalidateQueries({ queryKey: ['ai-drafts', conversationId] });
    },
  });
  const discard = useMutation({
    mutationFn: (target: AIDraft) => aiDraftApi.discard(conversationId, target.id),
    onSuccess: (changed) => {
      client.setQueryData(['ai-draft', conversationId, changed.id], changed);
      void client.invalidateQueries({ queryKey: ['ai-drafts', conversationId] });
      setActiveId(undefined);
      setAsking(true);
    },
  });
  const root = useRef<HTMLElement>(null);
  const field = useRef<HTMLTextAreaElement>(null);
  // "Choose one": the form, with the Procedure field focused instead of the request.
  const toProcedure = () => {
    wantProcedure.current = true;
    again();
    setFocusTick((tick) => tick + 1);
  };
  useProcedureWish(conversationId, () => toProcedure());
  // "Choose one" with nothing left to choose from: the request field takes the focus.
  const nothingToChoose = showForm && procedures.settled && procedures.live.length === 0;
  useEffect(() => {
    if (!nothingToChoose || !wantProcedure.current) return;
    wantProcedure.current = false;
    field.current?.focus();
  }, [nothingToChoose, focusTick]);
  // With the live procedures already read, the Procedure field is there with the form and has the focus by now.
  useEffect(() => { if (showForm && !wantProcedure.current && !(document.activeElement instanceof HTMLSelectElement)) field.current?.focus(); }, [showForm]);
  const write = (request: string, procedure: ProcedureChoice = procedures.live.length > 0 ? choice : '') => ask.mutate({ request, procedure });
  const onKey = (event: ReactKeyboardEvent) => {
    if (event.key === 'Escape') { event.preventDefault(); onClose(); }
  };
  const onPromptKey = (event: ReactKeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) { event.preventDefault(); if (!ask.isPending) write(prompt); }
  };
  const again = () => {
    setPrompt(draft?.prompt ?? prompt);
    if (draft) setChoice(choiceOf(draft));
    setActiveId(undefined);
    setAsking(true);
  };
  const use = (how: DraftUse) => {
    if (draft?.text) onUse(draft.text, how, draft.id, warningTexts(draft));
  };
  const refused = ask.isError && <p role="alert" className="ai-draft-problem">{refusalCode(ask.error) === 'procedure_not_live' ? text.procedureGone : ask.error instanceof Error && ask.error.message ? ask.error.message : text.failed(null)}
    {' '}<SettingsWay code={refusalCode(ask.error)} canManage={canManage} /></p>;
  return (
    <section className="ai-draft" aria-label={text.heading} ref={root} onKeyDown={onKey}>
      <header className="ai-draft-head">
        <SparklesIcon /><h3>{text.heading}</h3>
        <button type="button" className="icon-button" aria-label={text.close} title={text.close} onClick={onClose}><XIcon /></button>
      </header>
      {list.isError && !id && <p role="alert" className="ai-draft-problem">{text.loadFailed}</p>}
      {current.isError && id && <p role="alert" className="ai-draft-problem">{text.loadFailed}</p>}
      {showForm && (
        <form className="ai-draft-form" onSubmit={(event) => { event.preventDefault(); write(prompt); }}>
          <label htmlFor={`ai-draft-prompt-${conversationId}`}>{text.promptLabel}</label>
          <textarea id={`ai-draft-prompt-${conversationId}`} ref={field} rows={2} maxLength={2000} value={prompt} placeholder={text.promptPlaceholder}
            onChange={(event) => setPrompt(event.target.value)} onKeyDown={onPromptKey} />
          <ProcedureSelect id={`ai-draft-procedure-${conversationId}`} value={choice} onChange={setChoice} live={procedures.live} focusWanted={wantProcedure} focusTick={focusTick + procedures.live.length} />
          <div className="ai-draft-row">
            <span className="ai-draft-count" aria-hidden="true">{text.promptCount(prompt.length)}</span>
            <button type="submit" className="primary-action" disabled={ask.isPending}>{text.write}</button>
          </div>
          {refused}
        </form>
      )}
      {draft && writing(draft) && <AILookups draft={draft} canManage={canManage ?? false} />}
      {draft && writing(draft) && (
        <div className="ai-draft-row ai-draft-writing">
          <span role="status"><span className="ai-draft-pulse" aria-hidden="true" />{askingNow(draft) ?? text.writing}</span>
          <button type="button" disabled={discard.isPending} onClick={() => discard.mutate(draft)}>{text.stop}</button>
        </div>
      )}
      {draft && (draft.status === 'failed' || draft.status === 'cancelled' || (draft.status === 'ready' && draft.outcome !== null)) && (
        <div className="ai-draft-row">
          <p role="alert" className="ai-draft-problem">{text.failed(draft.status === 'cancelled' ? draft.error_code ?? 'cancelled' : draft.error_code)}
            {' '}<SettingsWay code={draft.error_code} canManage={canManage} /></p>
          {/* Try again asks at once with the same prompt; New draft lets the person change it first. */}
          <button type="button" disabled={ask.isPending} onClick={() => { setPrompt(draft.prompt); write(draft.prompt, choiceOf(draft)); }}>{text.tryAgain}</button>
          <button type="button" onClick={again}>{text.again}</button>
          {refused}
        </div>
      )}
      {draft?.status === 'ready' && draft.outcome === null && draft.text && <ReadyDraft draft={draft} hasText={hasText} onUse={use} onDiscard={() => discard.mutate(draft)} onAgain={again} busy={discard.isPending} canManage={canManage} agentId={agentId} onChoose={toProcedure} />}
    </section>
  );
}

function ReadyDraft({ draft, hasText, onUse, onDiscard, onAgain, busy, canManage, agentId, onChoose }: { draft: AIDraft; hasText: boolean; onUse: (how: DraftUse) => void; onDiscard: () => void; onAgain: () => void;
  busy: boolean; canManage: boolean; agentId?: string; onChoose: () => void }) {
  const warnings = otherWarnings(draft);
  return (
    <div className="ai-draft-ready">
      {warnings.length > 0 && (
        <div className="ai-draft-check" role="alert">
          <strong>{text.checkHeading}</strong>
          <span>{text.checkBody}</span>
          <ul>{warnings.map((warning) => <li key={warning.kind + warning.value}><code>{warning.value}</code> <span>({text.warningKind[warning.kind] ?? warning.kind})</span></li>)}</ul>
        </div>
      )}
      <WriterWarning draft={draft} />
      <HandOff draft={draft} />
      <ProcedureLine draft={draft} agentId={agentId} onChoose={onChoose} />
      <p className="ai-draft-text" tabIndex={0}>{draft.text}</p>
      {draft.missing_info && <p className="ai-draft-missing"><strong>{text.missingInfo}:</strong> {draft.missing_info}</p>}
      <AISources sources={draft.sources} empty={text.noSources} />
      <AILookups draft={draft} canManage={canManage} />
      <p className="ai-draft-quiet">{text.editable}</p>
      <div className="ai-draft-actions">
        <button type="button" className="primary-action" title={hasText ? text.replaceTitle : undefined} onClick={() => onUse('replace')}>{hasText ? text.replace : text.useDraft}</button>
        {hasText && <button type="button" onClick={() => onUse('below')}>{text.insertBelow}</button>}
        <button type="button" className="ghost" disabled={busy} onClick={onDiscard}>{text.discard}</button>
        <button type="button" className="ai-draft-again" onClick={onAgain}>{text.again}</button>
      </div>
    </div>
  );
}
