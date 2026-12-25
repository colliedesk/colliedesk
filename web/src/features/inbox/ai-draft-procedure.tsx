import { useEffect, useRef } from 'react';
import type { MutableRefObject } from 'react';
import { useQuery } from '@tanstack/react-query';
import { aiProcedureApi } from '../../api/ai-procedures';
import { request } from '../../api/client';
import { useHolds } from '../../lib/permissions-context';
import { TriangleAlertIcon } from '../../ui/icons';
import { aiDraftSchema } from './ai-draft-api';
import type { AIDraft } from './ai-draft-api';
import { aiDraftMessages as text } from './ai-draft-messages';
import './ai-draft-procedure.css';

// Which procedure a draft follows, the choice in Draft with AI, and the warning when it hands the request to a
// person (#825). All in the AI draft chunk.

// '' lets AI choose, 'none' follows none, and an id follows that live procedure.
export type ProcedureChoice = string;

// The choice a draft was asked with: only a person's own choice is kept.
export const choiceOf = (draft: AIDraft | undefined): ProcedureChoice => (draft?.procedure_chosen_by !== 'person' ? '' : draft.procedure ? draft.procedure.id ?? '' : 'none');

// createDraft asks for a draft. The procedure goes only when a person chose one or none.
export const createDraft = (conversation: string, prompt: string, choice: ProcedureChoice) =>
  request(`/api/v1/conversations/${conversation}/ai-drafts`, aiDraftSchema, { method: 'POST', body: JSON.stringify({ prompt, ...(choice && { procedure_id: choice }) }) });

export function useLiveProcedures(enabled: boolean) {
  const list = useQuery({ queryKey: ['ai-procedures'], queryFn: () => aiProcedureApi.list(), enabled });
  // settled: the list was read (or could not be), so an empty one means there is nothing to choose.
  return { live: (list.data?.items ?? []).filter((item) => item.live_version !== null).sort((a, b) => a.name.localeCompare(b.name)), refetch: list.refetch, settled: list.isFetched };
}

// "Choose one" may be pressed on the automatic draft card, away from the panel that has the field: the wish waits
// here until the panel of that conversation takes it.
let wished: string | undefined;
const wishes = new Set<() => void>();
export function chooseProcedureIn(conversation: string) {
  wished = conversation;
  for (const take of [...wishes]) take();
}
export function useProcedureWish(conversation: string, onWish: () => void) {
  const latest = useRef(onWish);
  latest.current = onWish;
  useEffect(() => {
    const take = () => {
      if (wished !== conversation) return;
      wished = undefined;
      latest.current();
    };
    take();
    wishes.add(take);
    return () => { wishes.delete(take); };
  }, [conversation]);
}

export function ProcedureSelect({ id, value, onChange, live, focusWanted, focusTick }: {
  id: string; value: ProcedureChoice; onChange: (choice: ProcedureChoice) => void; live: { id: string; name: string }[]; focusWanted: MutableRefObject<boolean>; focusTick: number;
}) {
  const field = useRef<HTMLSelectElement>(null);
  useEffect(() => {
    if (!focusWanted.current || !field.current) return;
    field.current.focus();
    focusWanted.current = false;
  }, [focusWanted, focusTick]);
  if (live.length === 0) return null;
  return (
    <div className="ai-draft-procedure">
      <label htmlFor={id}>{text.procedure}</label>
      <select id={id} ref={field} value={value} onChange={(event) => onChange(event.target.value)}>
        <option value="">{text.letAI}</option>
        {live.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
        <option value="none">{text.noProcedure}</option>
      </select>
    </div>
  );
}

const ListGlyph = () => <svg className="icon" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false"><path d="M9 6h11M9 12h11M9 18h11M4 6h.01M4 12h.01M4 18h.01" /></svg>;

// ProcedureLine says over a draft's text which procedure it follows; nothing when none was asked for.
export function ProcedureLine({ draft, agentId, onChoose }: { draft: AIDraft; agentId?: string; onChoose?: () => void }) {
  // The procedure's page is in Settings, which only those who read the AI settings open.
  const linked = useHolds()('ai_settings:read');
  const procedure = draft.procedure;
  // A procedure a person chose has no pick; a draft that asked for nothing has neither.
  if (!draft.procedure_pick && !procedure) return null;
  if (draft.procedure_pick === 'failed') {
    return <p className="ai-procedure" data-failed><TriangleAlertIcon /><span><b>{text.pickFailed}</b> {text.pickFailedRest}
      {onChoose && <> <button type="button" className="link-button" onClick={onChoose}>{text.chooseOne}</button></>}</span></p>;
  }
  const who = draft.requested_by_agent_id && draft.requested_by_agent_id === agentId ? text.you : text.aPerson;
  if (!procedure) return <p className="ai-procedure"><ListGlyph /><span>{draft.procedure_chosen_by === 'person' ? text.writtenWithout(who) : text.noneFits}</span></p>;
  return (
    <p className="ai-procedure"><ListGlyph /><span>{text.follows}{' '}
      {linked && procedure.id ? <a href={`/settings/ai#procedure-${procedure.id}`} target="_blank" rel="noopener">{procedure.name}<span className="sr-only">{text.newTab}</span></a>
        : <b>{procedure.name}</b>}
      {text.version(procedure.version)}{procedure.chosen_by === 'person' && text.chosenBy(who)}</span></p>
  );
}

// HandOff is the warning of a draft whose procedure says a person should take the request.
export function HandOff({ draft }: { draft: AIDraft }) {
  if (!draft.procedure?.handed_off) return null;
  const reason = draft.procedure.handoff_reason?.replace(/[.\s]+$/, '');
  return <div className="ai-who" role="alert"><TriangleAlertIcon /><span><b>{text.forPerson}</b> {reason && `${reason}. `}{text.forPersonRest}</span></div>;
}
