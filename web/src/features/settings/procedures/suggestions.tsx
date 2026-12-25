import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { aiProcedureApi } from '../../../api/ai-procedures';
import type { AIProcedureSuggestionInput, AIProcedureSuggestionRun } from '../../../api/ai-procedures';
import { InvalidRequestError, PlanLimitError } from '../../../api/client';
import { useCreateMutation } from '../../../api/use-create';
import { Dialog } from '../../../ui/dialog';
import { InfoIcon, UserIcon } from '../../../ui/icons';
import { SkeletonLine } from '../../../ui/skeleton';
import { money } from '../ai-level-dialogs';
import { procedureMessages as m } from './procedure-messages';
import { problemCode, problemText } from './procedure-problem';

export const runGoes = (run: AIProcedureSuggestionRun | null | undefined) => run?.state === 'queued' || run?.state === 'running';

// The reasons that have their own words; any other code is the provider not answering.
const reasons: Record<string, string> = {
  ai_allowance_reached: m.allowanceUsed, ai_feature_off: m.noModel, procedure_limit: m.noRoom, ai_failed: m.unusable,
  auth: m.keyRefused, permission: m.keyRefused, quota_exhausted: m.outOfCredit, workspace_locked: m.locked, internal: m.unfinished, interrupted: m.unfinished,
};

interface CardProps {
  // null before the first run.
  run: AIProcedureSuggestionRun | null;
  hasItems: boolean;
  // Suggestions nobody has made live yet: none left, and the run's line about what is below goes.
  unread: number;
  stopping: boolean;
  onSuggest: () => void;
  onStop: (run: AIProcedureSuggestionRun) => void;
}

// What the history suggestions come to, under the procedures: the offer before the first run, then the run.
export function SuggestionCard({ run, hasItems, unread, stopping, onSuggest, onStop }: CardProps) {
  if (!run) return <Card>
    <h2>{hasItems ? m.offerHeading : m.offerAlsoHeading}</h2>
    <p data-quiet="consequence">{m.offerBody}</p>
    <div className="button-row"><button type="button" onClick={onSuggest}>{m.suggest}</button></div>
    <p className="muted-copy">{m.nothingLive}</p>
  </Card>;

  if (runGoes(run)) {
    // The history is read in one call: there is nothing to count until the kinds are known.
    const writing = run.conversations_read > 0 && run.kinds > 0;
    return <Card>
      <h2 aria-live="polite">{writing ? m.writing(Math.min(run.written + 1, run.kinds), run.kinds) : m.reading(run.conversations)}</h2>
      {writing && <div className="ai-bar" role="progressbar" aria-label={m.writtenBar} aria-valuemin={0} aria-valuemax={run.kinds} aria-valuenow={run.written}>
        <i style={{ width: `${Math.round((run.written / run.kinds) * 100)}%` }} /></div>}
      <p>{run.minutes_left ? m.minutesLeft(run.minutes_left) : m.youCanLeave}</p>
      <button type="button" disabled={stopping} onClick={() => onStop(run)}>{m.stop}</button>
    </Card>;
  }

  if (run.state === 'too_few') return <Card><h2>{m.fewHeading}</h2><p data-quiet="state">{m.notEnough(run.conversations, 20)}</p></Card>;
  // What it wrote has all been read or removed: there is nothing left to say about it.
  if (run.written > 0 && unread === 0) return null;
  // Of those it wrote, only the ones still unread are pointed to.
  const below = Math.min(run.written, unread);
  if (run.state === 'cancelled') return <Card><h2 aria-live="polite">{m.stopped(below)}</h2></Card>;
  if (run.state === 'failed') return <Card>
    <h2>{m.failedHeading}</h2>
    <p role="alert">{reasons[run.error_code ?? ''] ?? m.noAnswer} {m.added(below)}</p>
    <button type="button" onClick={onSuggest}>{m.tryAgain}</button>
  </Card>;
  if (run.written > 0) return null;
  // No kind left that a procedure does not have already, as against kinds that could not be written.
  const covered = hasItems && run.kinds === 0;
  return <Card><h2>{covered ? m.nothingNewHeading : m.nothingHeading}</h2><p data-quiet="state">{covered ? m.nothingNewBody : m.nothingBody}</p></Card>;
}

const Card = ({ children }: { children: ReactNode }) => <section className="panel pr-suggest" aria-label={m.suggestionsRegion}>{children}</section>;

interface DialogProps {
  onClose: () => void;
  onStarted: (run: AIProcedureSuggestionRun) => void;
  // Someone else started one: show it.
  onRunning: () => void;
  onOpenFeatures: () => void;
}

// What it reads, what it costs and where it goes, before anything is sent.
export function SuggestDialog({ onClose, onStarted, onRunning, onOpenFeatures }: DialogProps) {
  const estimate = useQuery({ queryKey: ['ai-procedure-suggestion-estimate'], queryFn: aiProcedureApi.suggestionEstimate, retry: false, staleTime: 0, gcTime: 0 });
  const start = useCreateMutation({
    create: (input: AIProcedureSuggestionInput, key: string) => aiProcedureApi.suggest(input, key),
    onSuccess: onStarted,
    onError: (error) => {
      const code = problemCode(error);
      if (code === 'already_running') onRunning();
      else if (code === 'estimate_changed') void estimate.refetch();
    },
  });
  const shown = estimate.data;
  const price = shown?.estimate_micro_usd ?? null;
  // Reading again changes nothing until someone turns drafts on: the way there instead of another try.
  const draftsOff = problemCode(estimate.error) === 'ai_feature_off';
  const included = shown?.allowance_left_micro_usd != null;
  const blocked = !shown || !shown.enough || shown.allowance_short || start.isPending;
  const refusal = start.error && (problemCode(start.error) === 'estimate_changed' ? m.estimateChanged
    : start.error instanceof PlanLimitError ? start.error.message : problemText(start.error));
  return (
    <Dialog title={m.suggestTitle} onClose={onClose} closeLabel={m.cancel} className="ai-dialog"
      onSubmit={() => { if (shown && !blocked) start.mutate({ confirm: true, estimate_micro_usd: shown.estimate_micro_usd }); }}
      footer={<><button type="button" autoFocus className="ghost" onClick={onClose}>{m.cancel}</button>
        <button type="submit" className="primary-action" disabled={blocked}>{price !== null && !included ? m.suggestFor(money(price)) : m.suggest}</button></>}>
      {refusal && <p role="alert" className="error-copy">{refusal}</p>}
      {draftsOff && <div role="alert" className="pr-suggest-failed"><p className="warning-note">{m.turnDraftsOn}</p>
        <button type="button" onClick={onOpenFeatures}>{m.openFeatures}</button></div>}
      {estimate.isError && !draftsOff && <div role="alert" className="pr-suggest-failed"><p className="error-copy">{estimate.error instanceof InvalidRequestError ? estimate.error.message : m.estimateFailed}</p>
        <button type="button" onClick={() => void estimate.refetch()}>{m.tryAgain}</button></div>}
      {!shown && !estimate.isError && <SkeletonLine width="60%" />}
      {shown && !shown.enough && <p className="warning-note">{m.notEnough(shown.available, shown.min_conversations)}</p>}
      {shown?.enough && <>
        {shown.allowance_short && <p role="alert" className="warning-note">{m.includedShort}</p>}
        <dl className="pr-suggest-facts" aria-busy={estimate.isFetching}>
          <div><dt>{m.reads}</dt><dd>{m.readsValue(shown.conversations)}<small>{m.readsNote}</small></dd></div>
          <div><dt>{m.cost}</dt><dd>{price !== null ? m.about(money(price)) : m.billedByProvider}
            <small>{price === null ? m.onYourKey : included ? m.fromIncluded : m.onServer}</small></dd></div>
          <div><dt>{m.time}</dt><dd>{m.timeValue(Math.max(shown.minutes, 1))}<small>{m.canLeave}</small></dd></div>
        </dl>
        <ul className="pr-facts">
          <li><UserIcon /><span>{m.upTo(shown.max_suggestions)}</span></li>
          <li><InfoIcon /><span>{m.sentTo(shown.provider_label)}</span></li>
        </ul>
      </>}
    </Dialog>
  );
}
