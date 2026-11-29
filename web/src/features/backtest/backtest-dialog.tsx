import { useEffect, useId, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { aiApi } from '../../api/ai';
import { backtestsApi } from '../../api/backtests';
import type { BacktestInput, Backtest, BacktestKnowledge, BacktestModelInput } from '../../api/backtests';
import { InvalidRequestError } from '../../api/client';
import { useCreateMutation } from '../../api/use-create';
import { formatDay } from '../../lib/format-date';
import { Dialog, Field } from '../../ui/dialog';
import { HelpTip } from '../../ui/help-tip';
import { PlusIcon, XIcon } from '../../ui/icons';
import { SkeletonLine } from '../../ui/skeleton';
import { slotChoices } from '../settings/ai-slot-choice';
import { errorCode } from './backtest-data';
import { backtestMessages as m } from './backtest-messages';

const g = m.autoAnswer;
import { modelName } from './backtest-format';

// The run dialog: how many conversations (or, run again, the same ones as an earlier run), which knowledge, the models
// that draft (two or three compare them on one sample), and the estimate (who receives what, the calls, the cost, the
// time) before anything is sent. Confirming sends the estimate shown; a server that would now cost otherwise refuses it
// (409 backtest_estimate_changed), and the dialog shows the new one to confirm again.

interface ModelRow { key: number; source: string; model: string }

const same = (a: ModelRow, b: ModelRow) => a.source === b.source && a.model === b.model;
const input = (row: ModelRow): BacktestModelInput =>
  row.source === 'server' ? { source: 'server', model: row.model } : { source: 'provider', provider_id: row.source, model: row.model };

// gate starts a check of the workspace for auto-answer (#281, "Run the replay"): the server picks its conversations (400, as of
// each reply, none a failed check replayed) and drafts with the Reply drafts model, so there is nothing to type or pick.
export function BacktestDialog({ onClose, onStarted, openRun, addProvider, pickDrafts, sampleOf, gate = false, timezone = 'UTC' }: {
  onClose: () => void; onStarted: (run: Backtest) => void; openRun: (children: ReactNode) => ReactNode; addProvider: ReactNode; pickDrafts: ReactNode;
  sampleOf?: Backtest; gate?: boolean; timezone?: string;
}) {
  const id = useId();
  const [typed, setTyped] = useState('');
  const [knowledge, setKnowledge] = useState<BacktestKnowledge>(sampleOf ? 'current' : 'as_of_reply');
  const [size, setSize] = useState<number>();
  // The typed number is asked for once typing pauses.
  useEffect(() => {
    const value = Number.parseInt(typed, 10);
    const timer = setTimeout(() => setSize(Number.isFinite(value) && value >= 1 ? Math.min(value, 1000) : undefined), 300);
    return () => clearTimeout(timer);
  }, [typed]);
  const settings = useQuery({ queryKey: ['ai-settings'], queryFn: aiApi.settings });
  const slot = settings.data?.slots.find((item) => item.slot === 'draft');
  const choice = slot && settings.data ? slotChoices(slot, settings.data) : undefined;
  const choices = choice?.choices ?? [];
  const pickable = choices.reduce((sum, item) => sum + item.models.length, 0);
  // Model 1 is the Reply drafts model; more compare others on the same conversations.
  const [rows, setRows] = useState<ModelRow[]>([]);
  const nextKey = useRef(1);
  const addButton = useRef<HTMLButtonElement>(null);
  const focusRow = useRef<number | null>(null);
  const firstSource = choice?.chosen;
  const firstModel = slot?.model;
  useEffect(() => {
    if (rows.length === 0 && firstSource && firstModel) setRows([{ key: 0, source: firstSource, model: firstModel }]);
  }, [rows.length, firstSource, firstModel]);
  useEffect(() => {
    if (focusRow.current === null) return;
    const row = focusRow.current;
    focusRow.current = null;
    (document.getElementById(`${id}-provider-${row}`) ?? document.getElementById(`${id}-model-${row}`))?.focus();
  }, [rows.length, id]);
  const duplicate = rows.findIndex((row, index) => rows.slice(0, index).some((earlier) => same(earlier, row)));
  // Only the feature's model: nothing is sent, the server uses its own.
  const drafts = rows.length > 1 ? rows.map(input) : undefined;
  const asked: BacktestInput = gate ? { purpose: 'auto_answer_gate' } : { sample_size: sampleOf ? undefined : size, knowledge, drafts, sample_of: sampleOf?.id };
  const estimate = useQuery({ queryKey: ['backtest-estimate', gate ? 'auto_answer_gate' : null, asked.sample_size ?? null, knowledge, JSON.stringify(drafts ?? null), sampleOf?.id ?? null],
    queryFn: () => backtestsApi.estimate(asked), enabled: duplicate < 0, retry: false });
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
  // While a model is picked twice nothing is asked: the last estimate keeps its numbers, never an endless skeleton.
  const last = useRef(estimate.data);
  if (estimate.data) last.current = estimate.data;
  const shown = duplicate < 0 ? estimate.data : last.current;
  const counted = shown ?? last.current;
  const count = shown?.sample_size ?? 0;
  const sorts = shown?.sorting?.sort_size ?? 0;
  const cost = shown?.estimate_micro_usd ?? null;
  const recipients = shown?.recipients ?? [];
  const onServer = recipients.some((item) => item.source === 'server');
  const models = rows.length || 1;
  const many = (shown?.per_model.length ?? 0) > 1;
  // Too few replies: the run only sorts the inbox, so there is no knowledge to pick and no model to compare.
  const sortOnly = shown !== undefined && !shown.enough_replies && !sampleOf && !gate;
  const blocked = !shown || (count === 0 && sorts === 0) || shown.allowance_short !== null || duplicate >= 0 || start.isPending || refusal?.code === 'backtest_running';
  const label = refusal?.code === 'backtest_estimate_changed' && cost !== null ? m.runFor(m.usd(cost))
    : gate ? g.run(count)
    : sortOnly ? m.sortCount(sorts)
      : shown?.capped_to !== null && shown?.capped_to !== undefined ? (models > 1 ? m.runEach(count) : m.runCount(count))
        : models > 1 ? m.runModels(models) : m.runBacktest;
  const submit = () => {
    if (!shown || blocked) return;
    setRefusal(undefined);
    // What the person asked for, never the count the estimate cut it to: the server cuts it again the same way.
    start.mutate({ ...asked, estimate_micro_usd: shown.estimate_micro_usd });
  };
  const alert = refusal && <p role="alert" tabIndex={-1} ref={alertRef} className="error-copy">{refusal.code === 'backtest_estimate_changed' ? m.estimateChanged
    : refusal.code === 'backtest_running' ? <>{m.alreadyRunning} {openRun(m.openIt)}</> : refusal.message}</p>;
  const estimateCode = errorCode(estimate.error);
  const day = sampleOf ? formatDay(sampleOf.created_at, timezone) : '';
  const providerLabel = (source: string) => choices.find((item) => item.value === source)?.label ?? source;
  const setRow = (index: number, next: Partial<ModelRow>) => setRows((list) => list.map((row, i) => (i === index ? { ...row, ...next } : row)));
  const add = () => {
    const first = choices[0];
    if (!first) return;
    const key = nextKey.current++;
    const taken = (source: string, model: string) => rows.some((row) => row.source === source && row.model === model);
    const pick = choices.flatMap((item) => item.models.map((model) => ({ source: item.value, model }))).find((option) => !taken(option.source, option.model))
      ?? { source: first.value, model: first.models[0] ?? '' };
    focusRow.current = rows.length;
    setRows((list) => [...list, { key, ...pick }]);
  };
  const remove = (index: number) => {
    setRows((list) => list.filter((_, i) => i !== index));
    requestAnimationFrame(() => addButton.current?.focus());
  };
  const title = gate ? g.dialogTitle : sampleOf ? m.rerunTitle : m.dialogTitle;
  return (
    <Dialog title={title} titleTip={<HelpTip label={title} text={m.dialogTip} link={{ href: sampleOf ? m.rerunDocs : m.docs, label: m.learnMore }} />}
      help={gate ? g.dialogHelp : sampleOf ? m.rerunHelp(sampleOf.counts.sampled, day) : sortOnly ? m.dialogHelpSortOnly : m.dialogHelp}
      onClose={onClose} onSubmit={submit} closeLabel={m.cancel} className="ai-dialog bt-dialog"
      footer={<><a className="dialog-footer-left" href={m.docs} target="_blank" rel="noopener">{m.howItWorks}</a>
        <button type="button" className="ghost" onClick={onClose}>{m.cancel}</button>
        <button type="submit" className="primary-action" disabled={blocked}>{label}</button></>}>
      {alert}
      {/* A refusal says its reason and its fix; a failed read says so, with Try again, never "API 500". */}
      {estimate.isError && duplicate < 0 && (estimate.error instanceof InvalidRequestError
        ? <p role="alert" className="error-copy">{estimate.error.message}{estimateCode === 'ai_feature_off' && <> {pickDrafts}</>}</p>
        : <div role="alert" className="bt-estimate-failed"><p className="error-copy">{m.estimateFailed}.</p>
          <button type="button" onClick={() => void estimate.refetch()}>{m.retry}</button></div>)}
      {gate ? <div className="field"><span className="field-label">{m.sizeLabel}</span>
        {counted ? <p className="bt-fixed">{g.size(counted.sample_size)}{counted.skipped_checked > 0 && <small>{g.skipped(counted.skipped_checked)}</small>}</p>
          : estimate.isError ? <p className="bt-fixed">—</p> : <SkeletonLine width="12rem" />}</div>
        : sampleOf ? <div className="field"><span className="field-label">{m.sizeLabel}</span>
        {counted?.sample_of ? <p className="bt-fixed">{counted.sample_of.kept === 0 ? m.noneLeft(counted.sample_of.sample_size, day) : m.keptOf(counted.sample_of.kept, counted.sample_of.sample_size, day)}
          {counted.sample_of.kept < counted.sample_of.sample_size && counted.sample_of.kept > 0 && <small>{m.removedSince(counted.sample_of.sample_size - counted.sample_of.kept)}</small>}</p>
          : estimate.isError ? <p className="bt-fixed">—</p> : <SkeletonLine width="12rem" />}</div>
        : <Field label={m.sizeLabel} id={`${id}-size`} help={counted ? m.sizeHelp(counted.available) : undefined}>
          {(attrs) => <input {...attrs} autoFocus type="number" inputMode="numeric" min={1} max={1000} placeholder={String(counted ? Math.min(200, counted.available) : 200)} value={typed}
            onChange={(event) => setTyped(event.target.value)} />}
        </Field>}
      {shown?.allowance_short && <p className="warning-note" role="alert">{m.allowanceShort(m.usd(shown.allowance_short.left_micro_usd), shown.allowance_short.replays,
        m.usd(shown.allowance_short.needed_micro_usd))} {addProvider}</p>}
      {shown?.capped_to !== null && shown?.capped_to !== undefined && <p className="warning-note">{models > 1 ? m.allowanceCutEach(shown.capped_to) : m.allowanceCut(shown.capped_to)}</p>}
      {shown && !shown.enough_replies && !sampleOf && <p className="warning-note">{m.notEnoughShort(shown.available, shown.min_replies)}</p>}
      {shown?.sorting?.capped_to !== null && shown?.sorting?.capped_to !== undefined && <p className="warning-note">{m.allowanceCutSorts(shown.sorting.capped_to)}</p>}
      {gate && <div className="field"><span className="field-label">{m.knowledgeLabel}</span><p className="bt-fixed">{m.knowledgeThenOption}</p></div>}
      {!sortOnly && !gate && <fieldset className="ai-kind"><legend className="field-label">{m.knowledgeLabel}</legend>
        {([['as_of_reply', m.knowledgeThenOption, m.knowledgeThenOptionHelp], ['current', m.knowledgeNowOption, m.knowledgeNowOptionHelp]] as const).map(([value, option, help]) => <label key={value}>
          {/* Run again has no count to type: the focus goes to the knowledge picked. */}
          <input type="radio" name={`${id}-knowledge`} value={value} checked={knowledge === value} onChange={() => setKnowledge(value)}
            autoFocus={sampleOf !== undefined && value === knowledge} />
          <strong>{option}</strong><span>{help}</span></label>)}
      </fieldset>}
      <fieldset className="bt-models"><legend className="field-label">{sortOnly ? m.sortedBy : m.draftsBy}</legend>
        {pickable <= 1 || rows.length === 0 || sortOnly || gate ? <p className="bt-fixed">{counted ? <>{counted.draft.provider_label} · {modelName(counted.draft.model)}</> : estimate.isError ? '—' : <SkeletonLine width="10rem" />}</p> : <>
          {rows.map((row, index) => {
            const options = choices.find((item) => item.value === row.source)?.models ?? [];
            const dup = index === duplicate;
            const head = `${id}-head-${index}`;
            return <div key={row.key} className="bt-model" role="group" aria-labelledby={head}>
              <div className="bt-model-head"><span id={head}>{m.modelHead(index + 1)}</span>{index === 0 && <small>{m.replyDraftsModel}</small>}
                {index > 0 && <button type="button" className="icon-button" aria-label={m.removeModel(index + 1)} data-tip={m.removeTip} onClick={() => remove(index)}><XIcon /></button>}</div>
              <div className="bt-model-pick">
                {/* A select only with two or more choices: one provider is its name. */}
                {choices.length > 1 ? <select id={`${id}-provider-${index}`} aria-label={m.providerOf(index + 1)} value={row.source}
                  onChange={(event) => setRow(index, { source: event.target.value, model: choices.find((item) => item.value === event.target.value)?.models[0] ?? '' })}>
                  {choices.map((item) => <option key={item.value} value={item.value}>{item.label}</option>)}</select>
                  : <span className="bt-fixed">{providerLabel(row.source)}</span>}
                {options.length > 1 ? <select id={`${id}-model-${index}`} aria-label={m.modelOf(index + 1)} value={row.model} aria-invalid={dup || undefined} aria-describedby={dup ? `${id}-dup` : undefined}
                  onChange={(event) => setRow(index, { model: event.target.value })}>
                  {options.map((model) => <option key={model} value={model}>{model}</option>)}</select>
                  : <span className="bt-fixed">{modelName(row.model)}</span>}
              </div>
              {/* A closed select on touch can cut a long name: the full name is under it. */}
              <p className="bt-model-full">{modelName(row.model)}</p>
              {dup && <p id={`${id}-dup`} className="error-copy">{m.duplicateModel}</p>}
            </div>;
          })}
          {rows.length < 3 && <button ref={addButton} type="button" className="link-button bt-add-model" onClick={add}><PlusIcon />{m.compareWith}</button>}
        </>}
      </fieldset>
      {!estimate.isError && <dl className="ai-estimate" aria-busy={duplicate < 0 && estimate.isFetching}>
        {!shown ? <><div><dt>{m.sentTo}</dt><dd><SkeletonLine width="8rem" /></dd></div><div><dt>{m.calls}</dt><dd><SkeletonLine width="5rem" /></dd></div></> : <>
          {!sortOnly && <div><dt>{m.scoredByLabel}</dt><dd>{!many && shown.judge.model === shown.draft.model && shown.judge.provider_label === shown.draft.provider_label ? m.sameModelJudge
            : <>{shown.judge.provider_label}<small>{modelName(shown.judge.model)}{many && ` · ${m.sameForEvery}`}</small></>}</dd></div>}
          <div><dt>{m.sentTo}</dt><dd>{m.joinNames([...new Set(recipients.map((item) => item.provider_label))])}</dd></div>
          {many && shown.per_model.map((entry) => <div key={`${entry.source}:${entry.provider_id ?? ''}:${entry.model}`}><dt>{modelName(entry.model)}</dt>
            <dd>{entry.micro_usd !== null ? m.costValue(m.usd(entry.micro_usd)) : m.costOnKey}<small>{entry.source === 'provider' ? m.draftsOnKey(entry.calls) : m.draftsCount(entry.calls)}</small></dd></div>)}
          {many && <div><dt>{m.scoring}</dt><dd>{shown.judge.micro_usd !== null ? m.costValue(m.usd(shown.judge.micro_usd)) : m.costOnKey}<small>{m.scoresCount(shown.judge.calls)}</small></dd></div>}
          {(many || sampleOf) && <div><dt>{m.sorting}</dt><dd>{shown.sorting ? (shown.sorting.micro_usd !== null ? m.costValue(m.usd(shown.sorting.micro_usd)) : m.costOnKey) : m.reused}
            <small>{shown.sorting ? m.sortsOnce(shown.sorting.sort_size) : m.fromTheRun(day)}</small></dd></div>}
          {!many && <div><dt>{m.calls}</dt><dd>{m.callsValue(shown.calls)}<small>{sortOnly ? m.callsSortOnly : m.callsHelp(sorts)}</small></dd></div>}
          <div className={many ? 'bt-total' : undefined}><dt>{many ? m.total : m.cost}</dt>
            <dd>{cost !== null ? m.costValue(m.usd(cost)) : onServer ? m.costUnpriced : m.costOnKey}{many ? <small>{m.callsValue(shown.calls)} {m.callsWord}</small>
              : cost !== null && !onServer && <small>{m.costOnYourKey}</small>}</dd></div>
          {onServer && shown.allowance && <div><dt>{m.thisMonth}</dt><dd>{m.monthLeft(m.usd(shown.allowance.left_micro_usd), m.usd(shown.allowance.limit_micro_usd))}</dd></div>}
          <div><dt>{m.time}</dt><dd>{m.timeValue(Math.max(shown.minutes, 1))}{models > 1 && <small>{m.oneAfterAnother}</small>}</dd></div>
        </>}
      </dl>}
      {!sortOnly && <p className="consequence" data-quiet="consequence">{m.consequence}</p>}
      <ul className="ai-facts"><li>{m.facts[0]}</li><li>{models > 1 ? m.oneEmail : m.facts[1]}</li></ul>
    </Dialog>
  );
}
