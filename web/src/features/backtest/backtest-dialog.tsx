import { useEffect, useId, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { backtestsApi } from '../../api/backtests';
import type { Backtest, BacktestKnowledge } from '../../api/backtests';
import { InvalidRequestError } from '../../api/client';
import { useCreateMutation } from '../../api/use-create';
import { Dialog, Field } from '../../ui/dialog';
import { HelpTip } from '../../ui/help-tip';
import { SkeletonLine } from '../../ui/skeleton';
import { errorCode } from './backtest-data';
import { backtestMessages as m } from './backtest-messages';
import { modelName } from './backtest-format';

// The run dialog: how many conversations, which knowledge, and the estimate (who receives what, the calls, the cost,
// the time) before anything is sent. Confirming sends the estimate shown; a server that would now cost otherwise
// refuses it (409 backtest_estimate_changed), and the dialog shows the new one to confirm again.
export function BacktestDialog({ onClose, onStarted, openRun, addProvider, pickDrafts }: {
  onClose: () => void; onStarted: (run: Backtest) => void; openRun: (children: ReactNode) => ReactNode; addProvider: ReactNode; pickDrafts: ReactNode;
}) {
  const id = useId();
  const [typed, setTyped] = useState('');
  const [knowledge, setKnowledge] = useState<BacktestKnowledge>('as_of_reply');
  const [size, setSize] = useState<number>();
  // The typed number is asked for once typing pauses.
  useEffect(() => {
    const value = Number.parseInt(typed, 10);
    const timer = setTimeout(() => setSize(Number.isFinite(value) && value >= 1 ? Math.min(value, 1000) : undefined), 300);
    return () => clearTimeout(timer);
  }, [typed]);
  const asked = { sample_size: size, knowledge };
  const estimate = useQuery({ queryKey: ['backtest-estimate', size ?? null, knowledge], queryFn: () => backtestsApi.estimate(asked), retry: false });
  const [refusal, setRefusal] = useState<{ code: string; message: string }>();
  const alertRef = useRef<HTMLParagraphElement>(null);
  const start = useCreateMutation({
    create: (body: typeof asked & { estimate_micro_usd: number | null }, key: string) => backtestsApi.start(body, key),
    onSuccess: onStarted,
    onError: (error) => {
      const code = errorCode(error) ?? 'failed';
      setRefusal({ code, message: error.message });
      if (code === 'backtest_estimate_changed') void estimate.refetch();
      requestAnimationFrame(() => alertRef.current?.focus());
    },
  });
  // While a new estimate is read, the last one's numbers stay: the count does not jump to a skeleton.
  const last = useRef(estimate.data);
  if (estimate.data) last.current = estimate.data;
  const shown = estimate.data;
  const counted = shown ?? last.current;
  const count = shown?.sample_size ?? 0;
  const cost = shown?.estimate_micro_usd ?? null;
  const recipients = shown?.recipients ?? [];
  const onServer = recipients.some((item) => item.source === 'server');
  const sorts = shown?.sorting?.sort_size ?? 0;
  // Too few replies: the run only sorts the inbox, so there is no knowledge to pick.
  const sortOnly = shown !== undefined && !shown.enough_replies;
  const blocked = !shown || (count === 0 && sorts === 0) || shown.allowance_short !== null || start.isPending || refusal?.code === 'backtest_running';
  const label = refusal?.code === 'backtest_estimate_changed' && cost !== null ? m.runFor(m.usd(cost))
    : sortOnly ? m.sortCount(sorts)
      : shown?.capped_to !== null && shown?.capped_to !== undefined ? m.runCount(count) : m.runBacktest;
  const submit = () => {
    if (!shown || blocked) return;
    setRefusal(undefined);
    // What the person asked for, never the count the estimate cut it to: the server cuts it again the same way.
    start.mutate({ ...asked, estimate_micro_usd: shown.estimate_micro_usd });
  };
  const alert = refusal && <p role="alert" tabIndex={-1} ref={alertRef} className="error-copy">{refusal.code === 'backtest_estimate_changed' ? m.estimateChanged
    : refusal.code === 'backtest_running' ? <>{m.alreadyRunning} {openRun(m.openIt)}</> : refusal.message}</p>;
  const estimateCode = errorCode(estimate.error);
  return (
    <Dialog title={m.dialogTitle} titleTip={<HelpTip label={m.dialogTitle} text={m.dialogTip} link={{ href: m.docs, label: m.learnMore }} />}
      help={sortOnly ? m.dialogHelpSortOnly : m.dialogHelp} onClose={onClose} onSubmit={submit} closeLabel={m.cancel} className="ai-dialog bt-dialog"
      footer={<><a className="dialog-footer-left" href={m.docs} target="_blank" rel="noopener">{m.howItWorks}</a>
        <button type="button" className="ghost" onClick={onClose}>{m.cancel}</button>
        <button type="submit" className="primary-action" disabled={blocked}>{label}</button></>}>
      {alert}
      {/* A refusal says its reason and its fix; a failed read says so, with Try again, never "API 500". */}
      {estimate.isError && (estimate.error instanceof InvalidRequestError
        ? <p role="alert" className="error-copy">{estimate.error.message}{estimateCode === 'ai_feature_off' && <> {pickDrafts}</>}</p>
        : <div role="alert" className="bt-estimate-failed"><p className="error-copy">{m.estimateFailed}.</p>
          <button type="button" onClick={() => void estimate.refetch()}>{m.retry}</button></div>)}
      <Field label={m.sizeLabel} id={`${id}-size`} help={counted ? m.sizeHelp(counted.available) : undefined}>
        {(attrs) => <input {...attrs} autoFocus type="number" inputMode="numeric" min={1} max={1000} placeholder={String(counted ? Math.min(200, counted.available) : 200)} value={typed}
          onChange={(event) => setTyped(event.target.value)} />}
      </Field>
      {shown?.allowance_short && <p className="warning-note" role="alert">{m.allowanceShort(m.usd(shown.allowance_short.left_micro_usd), shown.allowance_short.replays,
        m.usd(shown.allowance_short.needed_micro_usd))} {addProvider}</p>}
      {shown?.capped_to !== null && shown?.capped_to !== undefined && <p className="warning-note">{m.allowanceCut(shown.capped_to)}</p>}
      {shown && !shown.enough_replies && <p className="warning-note">{m.notEnoughShort(shown.available, shown.min_replies)}</p>}
      {shown?.sorting?.capped_to !== null && shown?.sorting?.capped_to !== undefined && <p className="warning-note">{m.allowanceCutSorts(shown.sorting.capped_to)}</p>}
      {!sortOnly && <fieldset className="ai-kind"><legend className="field-label">{m.knowledgeLabel}</legend>
        {([['as_of_reply', m.knowledgeThenOption, m.knowledgeThenOptionHelp], ['current', m.knowledgeNowOption, m.knowledgeNowOptionHelp]] as const).map(([value, title, help]) => <label key={value}>
          <input type="radio" name={`${id}-knowledge`} value={value} checked={knowledge === value} onChange={() => setKnowledge(value)} />
          <strong>{title}</strong><span>{help}</span></label>)}
      </fieldset>}
      <div className="field"><span className="field-label">{sortOnly ? m.sortedBy : m.draftsBy}</span>
        {/* The Reply drafts model drafts; another is compared from the report once a run ended. */}
        <p className="bt-fixed">{counted ? <>{counted.draft.provider_label} · {modelName(counted.draft.model)}</> : estimate.isError ? '—' : <SkeletonLine width="10rem" />}</p></div>
      {!estimate.isError && <dl className="ai-estimate" aria-busy={estimate.isFetching}>
        {!shown ? <><div><dt>{m.sentTo}</dt><dd><SkeletonLine width="8rem" /></dd></div><div><dt>{m.calls}</dt><dd><SkeletonLine width="5rem" /></dd></div></> : <>
          {!sortOnly && <div><dt>{m.scoredByLabel}</dt><dd>{shown.judge.model === shown.draft.model && shown.judge.provider_label === shown.draft.provider_label ? m.sameModelJudge
            : <>{shown.judge.provider_label}<small>{modelName(shown.judge.model)}</small></>}</dd></div>}
          <div><dt>{m.sentTo}</dt><dd>{m.joinNames([...new Set(recipients.map((item) => item.provider_label))])}</dd></div>
          <div><dt>{m.calls}</dt><dd>{m.callsValue(shown.calls)}<small>{sortOnly ? m.callsSortOnly : m.callsHelp(sorts)}</small></dd></div>
          <div><dt>{m.cost}</dt><dd>{cost !== null ? m.costValue(m.usd(cost)) : onServer ? m.costUnpriced : m.costOnKey}
            {cost !== null && !onServer && <small>{m.costOnYourKey}</small>}</dd></div>
          {onServer && shown.allowance && <div><dt>{m.thisMonth}</dt><dd>{m.monthLeft(m.usd(shown.allowance.left_micro_usd), m.usd(shown.allowance.limit_micro_usd))}</dd></div>}
          <div><dt>{m.time}</dt><dd>{m.timeValue(Math.max(shown.minutes, 1))}</dd></div>
        </>}
      </dl>}
      {!sortOnly && <p className="consequence" data-quiet="consequence">{m.consequence}</p>}
      <ul className="ai-facts"><li>{m.facts[0]}</li><li>{m.facts[1]}</li></ul>
    </Dialog>
  );
}
